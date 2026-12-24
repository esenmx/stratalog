// The release path must emit one record as ONE intact JSON line. A
// print()-backed writer (chirp's addConsoleWriter default) chunks at
// platformPrintMaxChunkLength (1024-100 on Android, liblog's LOG_BUF_SIZE),
// so a long record became several logcat entries of broken JSON and
// concurrent printers could interleave between them. bootstrap.dart now
// constructs PrintConsoleWriter with a line-atomic `stdout.writeln` sink and
// chunking forced off.

import 'dart:convert';
import 'dart:io';

import 'package:checks/checks.dart';
import 'package:test/test.dart';

/// What platformPrintMaxChunkLength returns on Android
/// (chirp-0.9.0/lib/src/platform/platform_info_io.dart:29): `1024 - 100`.
/// A record longer than this proves the assertions below are not vacuous —
/// the default print() writer would have torn it.
const int androidPrintChunkLength = 1024 - 100;

// Under `flutter test` resolvedExecutable is flutter_tester, which never exits
// when spawned; FLUTTER_ROOT points at the SDK.
final String _dartExecutable = switch (Platform.environment['FLUTTER_ROOT']) {
  final root? => '$root/bin/dart${Platform.isWindows ? '.bat' : ''}',
  null => Platform.resolvedExecutable,
};

void main() {
  test('release branch wires a line-atomic stdout JSON writer', () async {
    final packageRoot = Directory('packages/stratalog').existsSync()
        ? 'packages/stratalog'
        : '.';
    final child = await Process.start(_dartExecutable, [
      '-Ddart.vm.product=true',
      'test/release_branch_probe.dart',
    ], workingDirectory: packageRoot);
    // A timed-out test still runs tearDowns, so a stalled child never orphans.
    addTearDown(() => child.kill(.sigkill));
    final (out, err) = await (
      child.stdout.transform(utf8.decoder).join(),
      child.stderr.transform(utf8.decoder).join(),
    ).wait;
    check(because: 'probe stderr: $err', await child.exitCode).equals(0);
    check(out).contains('writerType=PrintConsoleWriter');
    check(out).contains('outputIsCorePrint=false');
    check(out).contains('outputIsStdoutLineSink=true');
    check(out).contains('releaseFormatterUsed=true');
    check(
      because: 'record must bypass print() entirely',
      out,
    ).contains('zonePrintCount=0');

    final lines = const LineSplitter().convert(out);
    final jsonLines = [
      for (final line in lines)
        if (line.startsWith('{')) line,
    ];
    check(
      because: 'one record must reach stdout as one intact line',
      jsonLines.length,
    ).equals(1);
    check(jsonLines.single.length).isGreaterThan(androidPrintChunkLength);
    check(() => jsonDecode(jsonLines.single)).returnsNormally();
    check(jsonLines.single).contains('<2000-char blob elided>');

    final chunkLine = lines.singleWhere((l) => l.startsWith('maxChunkLength='));
    check(
      because: 'chunking must stay off where the platform default is 924',
      int.parse(chunkLine.substring('maxChunkLength='.length)),
    ).isGreaterThan(androidPrintChunkLength);
    // The child needs about 1 s of CPU, but up to 42 s wall on a loaded host.
  }, timeout: const Timeout(Duration(minutes: 2)));
}
