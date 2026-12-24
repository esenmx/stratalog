import 'package:checks/checks.dart';
import 'package:chirp/chirp.dart';
import 'package:stratalog/stratalog.dart';
import 'package:test/fake.dart';
import 'package:test/test.dart';

final class _FakeReporter implements CrashReporter {
  final errors = <(Object, String?, bool, StackTrace?)>[];
  final breadcrumbs = <(String, Map<String, Object?>?)>[];

  @override
  void recordError(
    Object error,
    StackTrace? stackTrace, {
    String? reason,
    bool fatal = false,
  }) {
    errors.add((error, reason, fatal, stackTrace));
  }

  @override
  void addBreadcrumb(String message, {Map<String, Object?>? data}) =>
      breadcrumbs.add((message, data));
}

/// Every member throws [UnimplementedError] — an Error, not an Exception.
final class _ThrowingReporter extends Fake implements CrashReporter;

/// Every member returns a future that rejects.
final class _RejectingReporter implements CrashReporter {
  @override
  Future<void> noSuchMethod(Invocation invocation) =>
      .error(StateError('sdk unreachable'));
}

void main() {
  tearDown(() => Chirp.root = null);

  ChirpLogger loggerWith(CrashReporterWriter writer) {
    Chirp.root = ChirpLogger().addWriter(writer);
    return Chirp.root.child(name: 'Auth');
  }

  test('errors report, lower levels breadcrumb, trace is dropped', () {
    final reporter = _FakeReporter();
    final stack = StackTrace.current;
    loggerWith(CrashReporterWriter(reporter))
      ..trace('ignored')
      ..info('breadcrumb me')
      ..error('boom', error: Exception('x'), stackTrace: stack)
      ..wtf('fatal boom', error: Exception('y'));

    check(reporter.breadcrumbs.map((b) => b.$1))
        .deepEquals(['[Auth/info] breadcrumb me']);
    check(reporter.errors.map((e) => (e.$2, e.$3)))
        .deepEquals([('[Auth] boom', false), ('[Auth] fatal boom', true)]);
    check(reporter.errors.first.$4).identicalTo(stack);
  });

  test('breadcrumbs carry record data; empty data maps to null', () {
    final reporter = _FakeReporter();
    loggerWith(CrashReporterWriter(reporter))
      ..info(
        '✗ NOT_FOUND /geo.v1.GeoService/GetCity',
        data: {'duration_ms': 12, 'error_code': 'geo.404'},
      )
      ..info('bare');

    check(reporter.breadcrumbs[0].$2)
        .isNotNull()
        .deepEquals({'duration_ms': 12, 'error_code': 'geo.404'});
    check(reporter.breadcrumbs[1].$2).isNull();
  });

  test('breadcrumb data is snapshotted at write time, not aliased', () {
    final reporter = _FakeReporter();
    final stats = <String, Object?>{'attempt': 1};
    loggerWith(CrashReporterWriter(reporter)).info('retrying', data: stats);

    // Caller keeps reusing its own map after the log call — a Sentry-style
    // SDK serializing the breadcrumb later would otherwise see the mutation.
    stats['attempt'] = 2;

    final captured = reporter.breadcrumbs.single.$2;
    check(captured).isNotNull().deepEquals({'attempt': 1});
  });

  test('message stands in when no error object is attached', () {
    final reporter = _FakeReporter();
    loggerWith(CrashReporterWriter(reporter)).error('plain message');
    check(reporter.errors.single.$1).equals('plain message');
  });

  test('shouldReport vetoes reports but not breadcrumbs', () {
    final reporter = _FakeReporter();
    loggerWith(
        CrashReporterWriter(
          reporter,
          shouldReport: (r) => r.error is! FormatException,
        ),
      )
      ..info('crumb', error: const FormatException())
      ..error('expected', error: const FormatException())
      ..error('unexpected', error: Exception('x'));

    check(reporter.breadcrumbs.single.$1).equals('[Auth/info] crumb');
    check(reporter.errors.single.$2).equals('[Auth] unexpected');
  });

  test('reportLevel: .warning reports warnings non-fatal, only wtf fatal', () {
    final reporter = _FakeReporter();
    loggerWith(CrashReporterWriter(reporter, reportLevel: .warning))
      ..warning('slow')
      ..error('boom')
      ..wtf('dead');

    check(reporter.errors.map((e) => e.$3)).deepEquals([false, false, true]);
  });

  test('breadcrumbLevel null gates the writer at reportLevel', () {
    final reporter = _FakeReporter();
    final writer = CrashReporterWriter(
      reporter,
      reportLevel: .warning,
      breadcrumbLevel: null,
    );
    loggerWith(writer)
      ..info('nope')
      ..warning('reported');

    check(writer.minLogLevel).equals(.warning);
    check(reporter.breadcrumbs).isEmpty();
    check(reporter.errors.map((e) => e.$2)).deepEquals(['[Auth] reported']);
  });

  test('a throwing backend (even an Error) never propagates to the caller', () {
    final logger = loggerWith(CrashReporterWriter(_ThrowingReporter()));
    check(() => logger.error('boom')).returnsNormally();
    check(() => logger.info('crumb')).returnsNormally();
  });

  test('a rejected reporter future never surfaces as a zone error', () async {
    loggerWith(CrashReporterWriter(_RejectingReporter()))
      ..error('boom')
      ..info('crumb');
    await pumpEventQueue(); // an uncaught error fails the test here
  });
}
