import 'dart:convert';
import 'dart:io';

import 'package:checks/checks.dart';
import 'package:chirp/chirp.dart';
import 'package:stratalog/stratalog.dart';
import 'package:test/test.dart';

import 'fixtures.dart';

/// The `data` field [VmStreamWriter] produces for [data].
Object? _encodedData(Map<String, Object?> data) =>
    VmStreamWriter(post: (_) {}).toRecordJson(record(data: data), 1)['data'];

void main() {
  test('record schema v1 matches the shared contract fixture', () {
    final rec = record(
      message: '← 200 GET https://api.example.com/users/42',
      loggerName: 'Network',
      data: {
        'status': 200,
        'body': {
          'id': 42,
          'name': 'Jane',
          'tags': ['a', 'b'],
        },
        'duration_ms': 12,
      },
    );
    final fixture = File('../../tools/strata/testdata/record_v1.json')
        .readAsStringSync();

    final json = VmStreamWriter(post: (_) {}).toRecordJson(rec, 1);

    check(json).deepEquals(jsonDecode(fixture) as Map<String, Object?>);
    // Key order too, everywhere: strata renders payloads in wire order.
    check(jsonEncode(json)).equals(jsonEncode(jsonDecode(fixture)));
  });

  // Strata's tests hold its record type and tables to the same file.
  test('wire_v1.json is what stratalog sends', () {
    final fixture = File('../../tools/strata/testdata/wire_v1.json')
        .readAsStringSync();
    Map<String, Object?> sent(LogRecord record) =>
        VmStreamWriter(post: (_) {}).toRecordJson(record, 1);

    check({
      'record': sent(
        record(
          level: .error,
          caller: .fromString('#0      main (package:app/boot.dart:12:3)'),
          data: {'k': 1},
          error: StateError('boom'),
          stackTrace: .fromString('#0 main (a.dart:1:1)'),
        ),
      ),
      'layers': {
        for (final name in LogPalette.domains.keys)
          name: sent(record(loggerName: name))['color'],
      },
      'levels': {
        for (final level in const <ChirpLogLevel>[
          .trace, .debug, .info, .notice, .success, //
          .warning, .error, .critical, .wtf,
        ])
          level.name: sent(record(level: level))['severity'],
      },
    }).deepEquals(jsonDecode(fixture) as Map<String, Object?>);
  });

  test('optional keys appear only when the record carries them', () {
    final json = VmStreamWriter(post: (_) {}).toRecordJson(
      record(
        level: .error,
        error: StateError('boom'),
        stackTrace: .fromString('#0 main (a.dart:1:1)'),
      ),
      7,
    );

    check(json['layer']).equals('App');
    check(json['color']).equals(LogPalette.hex(LogPalette.app));
    check(json['levelColor']).equals('#ff0000');
    check(json['error']).equals('Bad state: boom');
    check(json['stack']).equals('#0 main (a.dart:1:1)');
    check(json.keys).not((it) => it.contains('data'));
    check(json.keys).not((it) => it.contains('file'));
  });

  test('caller info omits empty method', () {
    final rec = record(
      message: 'partial caller',
      caller: .fromString('#0      (package:app/boot.dart:12:3)'),
    );
    final json = VmStreamWriter(post: (_) {}).toRecordJson(rec, 1);

    check(json['file']).equals('boot');
    check(json['line']).equals(12);
    check(json.keys).not((it) => it.contains('method'));
  });

  test('post test seam does not clobber shared VM history', () {
    configureLogging();
    LogLayer.app.info('live record');
    final live = Chirp.root.writers.whereType<VmStreamWriter>().single;

    VmStreamWriter(post: (_) {}).write(record(message: 'isolated test'));

    check(live.history.last['message']).equals('live record');
  });

  test('layer color follows the formatter, LogLayer declarations included', () {
    final domainColors = StructuredLogFormatter().domainColors;
    final posted = <Map<String, Object?>>[];
    Chirp.root = ChirpLogger().addWriter(VmStreamWriter(post: posted.add));
    const LogLayer('VmStreamCustom', color: Ansi256.green3_34).info('x');
    const LogLayer('Network', color: Ansi256.green3_34).info('x');
    Chirp.root = null;

    check(posted.map((r) => r['color'])).deepEquals([
      LogPalette.hex(Ansi256.green3_34),
      LogPalette.hex(LogPalette.resolve('Network', overrides: domainColors)),
    ]);
  });

  group('payload is JSON-safe', () {
    final cases = {
      ...jsonLeafCases,
      'finite double': (1.5, 1.5),
      'non-string keys': ({1: 'a'}, {'1': 'a'}),
    };
    for (final MapEntry(key: name, value: (input, expected)) in cases.entries) {
      test(name, () {
        final data = _encodedData({'k': input})! as Map<String, Object?>;
        check(jsonEncode(data['k'])).equals(jsonEncode(expected));
        check(() => jsonEncode(data)).returnsNormally();
      });
    }

    test('cycle', () {
      final cyclic = <String, Object?>{};
      cyclic['self'] = cyclic;
      final data = _encodedData({'k': cyclic})! as Map<String, Object?>;
      check(jsonEncode(data)).equals('{"k":{"self":"<cycle>"}}');
    });
  });

  test('ring buffer keeps the newest capacity records, oldest first', () {
    final writer = VmStreamWriter(capacity: 3, post: (_) {});
    for (var i = 0; i < 5; i++) {
      writer.write(record(message: 'r$i'));
    }

    check(writer.history.map((r) => r['seq'])).deepEquals([3, 4, 5]);
    check(writer.history.map((r) => r['message']))
        .deepEquals(['r2', 'r3', 'r4']);
  });

  test('a non-positive capacity keeps no history but still posts', () {
    final posted = <Map<String, Object?>>[];
    VmStreamWriter(capacity: -1, post: posted.add).write(record());

    check(posted).length.equals(1);
  });

  test('a failing post never throws into chirp or skips later writers', () {
    final later = <LogRecord>[];
    ChirpLogger()
        .addWriter(VmStreamWriter(post: (_) => throw StateError('closed')))
        .addWriter(DelegatedChirpWriter(later.add))
        .info('survives');

    check(later.single.message).equals('survives');
  });
}
