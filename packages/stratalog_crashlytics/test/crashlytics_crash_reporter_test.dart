import 'package:chirp/chirp.dart';
import 'package:firebase_crashlytics/firebase_crashlytics.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mockito/annotations.dart';
import 'package:mockito/mockito.dart';
import 'package:stratalog/stratalog.dart';
import 'package:stratalog_crashlytics/stratalog_crashlytics.dart';

import 'crashlytics_crash_reporter_test.mocks.dart';

@GenerateNiceMocks([MockSpec<FirebaseCrashlytics>()])
void main() {
  late MockFirebaseCrashlytics crashlytics;

  setUp(() {
    crashlytics = MockFirebaseCrashlytics();
    Chirp.root = ChirpLogger().addWriter(
      CrashReporterWriter(CrashlyticsCrashReporter(crashlytics)),
    );
  });

  tearDown(() => Chirp.root = null);

  // Matches recordError on the given value, any other argument wildcarded.
  Future<void> recordError({bool? fatal}) => crashlytics.recordError(
    any,
    any,
    reason: anyNamed('reason'),
    fatal: fatal ?? anyNamed('fatal'),
    information: anyNamed('information'),
    printDetails: anyNamed('printDetails'),
  );

  test('error record forwards with reason and non-fatal', () {
    final boom = Exception('boom');
    final stack = StackTrace.current;
    LogLayer.auth.error('Refresh failed', error: boom, stackTrace: stack);

    verify(
      crashlytics.recordError(boom, stack, reason: '[Auth] Refresh failed'),
    ).called(1);
  });

  test('above-error records forward as fatal', () {
    LogLayer.app.wtf('Invariant violated', error: StateError('x'));

    verify(recordError(fatal: true)).called(1);
  });

  test('info records become Crashlytics log breadcrumbs', () {
    LogLayer.network.info('token refreshed');

    verify(crashlytics.log('[Network/info] token refreshed')).called(1);
    verifyNever(recordError());
  });

  test('breadcrumb data is inlined into the Crashlytics log string', () {
    LogLayer.network.info(
      '✗ NOT_FOUND /geo.v1.GeoService/GetCity',
      data: {'duration_ms': 12, 'error_code': 'geo.404'},
    );

    verify(
      crashlytics.log(
        '[Network/info] ✗ NOT_FOUND /geo.v1.GeoService/GetCity '
        '{duration_ms: 12, error_code: geo.404}',
      ),
    ).called(1);
  });

  test('a rejected SDK future never surfaces as a zone error', () async {
    Future<void> reject(Invocation _) => .error(StateError('sdk unreachable'));
    when(recordError()).thenAnswer(reject);
    when(crashlytics.log(any)).thenAnswer(reject);

    LogLayer.app.error('boom');
    LogLayer.network.info('token refreshed');
    await pumpEventQueue(); // an uncaught error fails the test here
  });
}
