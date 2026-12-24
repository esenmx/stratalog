import 'package:checks/checks.dart';
import 'package:chirp/chirp.dart';
import 'package:stratalog/stratalog.dart';
import 'package:test/fake.dart';
import 'package:test/test.dart';

List<Type> _types() => [for (final w in Chirp.root.writers) w.runtimeType];

ChirpFormatter get _debugFormatter =>
    (Chirp.root.writers.first as IdeDebugConsoleWriter).formatter;

VmStreamWriter get _vmWriter =>
    Chirp.root.writers.whereType<VmStreamWriter>().single;

int get _lastSeq => switch (_vmWriter.history.last['seq']) {
  final int seq => seq,
  final other => throw StateError('expected int seq, got $other'),
};

// Tests run without dart.vm.product, so configureLogging() takes its debug
// branch — the default console writer under test is IdeDebugConsoleWriter.
// The release default is probed in release_console_writer_test.dart.
void main() {
  test('default debug console is the IDE writer', () {
    configureLogging();
    check(_types()).deepEquals([IdeDebugConsoleWriter, VmStreamWriter]);
  });

  test('vmStream: false leaves the VmStreamWriter out', () {
    configureLogging(vmStream: false);
    check(_types()).deepEquals([IdeDebugConsoleWriter]);
  });

  test('default debug console elides with defaultLayerElision', () {
    configureLogging();
    check(_debugFormatter).isA<ElidingFormatter>()
      ..has((f) => f.inner, 'inner').isA<StructuredLogFormatter>()
      ..has(
        (f) => f.layerElision,
        'layerElision',
      ).identicalTo(defaultLayerElision);
  });

  test('elision: null leaves the debug formatter unwrapped', () {
    configureLogging(elision: null);
    check(_debugFormatter).isA<StructuredLogFormatter>();
  });

  test('debugFormatter, elision and layerElision reach the debug console', () {
    final formatter = StructuredLogFormatter();
    const elision = ElisionConfig(maxStringChars: 8);
    configureLogging(
      debugFormatter: formatter,
      elision: elision,
      layerElision: const {},
    );
    check(_debugFormatter).isA<ElidingFormatter>()
      ..has((f) => f.inner, 'inner').identicalTo(formatter)
      ..has((f) => f.config, 'config').identicalTo(elision)
      ..has((f) => f.layerElision, 'layerElision').isEmpty();
  });

  test('crashReporter: adds one CrashReporterWriter after the VM writer', () {
    final reporter = _UnusedReporter();
    configureLogging(crashReporter: reporter);
    check(
      _types(),
    ).deepEquals([IdeDebugConsoleWriter, VmStreamWriter, CrashReporterWriter]);
    check(Chirp.root.writers.whereType<CrashReporterWriter>().single.reporter)
        .identicalTo(reporter);
  });

  test('minLevel: drops records below it', () {
    final records = <LogRecord>[];
    configureLogging(
      console: DelegatedChirpWriter(records.add),
      minLevel: .warning,
      vmStream: false,
    );
    LogLayer.app
      ..info('dropped')
      ..warning('kept');
    check(records.map((r) => '${r.message}')).deepEquals(['kept']);
  });

  test('console: with extra writers still adds no default console writer', () {
    final console = _StubWriter();
    final extra = _StubWriter();
    configureLogging(console: console, writers: [extra]);

    check(Chirp.root.writers.where((w) => w is! VmStreamWriter))
        .deepEquals([console, extra]);
  });

  test('re-calling configureLogging preserves history and monotonic seq', () {
    configureLogging(console: _StubWriter());
    LogLayer.app.info('first boot record');
    final firstSeq = _lastSeq;

    configureLogging(console: _StubWriter());
    LogLayer.app.info('after reconfigure');

    final messages = _vmWriter.history.map((r) => r['message']).toList();
    final tail = messages.sublist(messages.length - 2);
    check(tail).deepEquals(['first boot record', 'after reconfigure']);
    check(_lastSeq).equals(firstSeq + 1);
  });

  test('domainColors reach the VmStreamWriter, so strata matches console', () {
    configureLogging(
      elision: null,
      domainColors: const {'Payments': Ansi256.springGreen4_29},
    );
    Chirp.root.child(name: 'Payments').info('paid');

    check(_debugFormatter)
        .isA<StructuredLogFormatter>()
        .has((f) => f.domainColors['Payments'], 'Payments color')
        .equals(Ansi256.springGreen4_29);
    check(_vmWriter.history.last['color'])
        .equals(LogPalette.hex(Ansi256.springGreen4_29));
  });

  test(
    'vmStream: false clears buffered history while keeping seq monotonic',
    () {
      configureLogging(console: _StubWriter());
      LogLayer.app.info('before opt-out');
      final seqBefore = _lastSeq;

      configureLogging(console: _StubWriter(), vmStream: false);
      configureLogging(console: _StubWriter());
      check(_vmWriter.history).isEmpty();

      LogLayer.app.info('after re-enable');
      check(_lastSeq).isGreaterThan(seqBefore);
    },
  );
}

final class _StubWriter extends ChirpWriter {
  @override
  void write(LogRecord record) {}
}

final class _UnusedReporter extends Fake implements CrashReporter;
