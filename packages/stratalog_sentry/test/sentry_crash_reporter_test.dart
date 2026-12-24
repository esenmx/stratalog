import 'dart:convert';

import 'package:checks/checks.dart';
import 'package:chirp/chirp.dart';
import 'package:sentry/sentry.dart';
import 'package:stratalog/stratalog.dart';
import 'package:stratalog_sentry/stratalog_sentry.dart';
import 'package:test/test.dart';

void main() {
  final captured = <SentryEvent>[];
  final hints = <Hint>[];

  setUp(() async {
    captured.clear();
    hints.clear();
    await Sentry.init((options) {
      options
        ..dsn = 'https://public@sentry.example.com/1'
        ..beforeSend = (event, hint) {
          captured.add(event);
          hints.add(hint);
          return null; // capture locally, never send
        };
    });
    Chirp.root = ChirpLogger().addWriter(
      CrashReporterWriter(const SentryCrashReporter()),
    );
  });

  tearDown(() async {
    Chirp.root = null;
    await Sentry.close();
  });

  // CrashReporterWriter never awaits the adapter's future; give the hub's
  // task queue a beat before asserting.
  Future<void> settle() => Future<void>.delayed(.zero);

  test('error record becomes a Sentry event with the thrown error', () async {
    final boom = Exception('boom');
    final stack = StackTrace.fromString('#0 refresh (package:app/a.dart:7:3)');
    LogLayer.auth.error('Refresh failed', error: boom, stackTrace: stack);
    await settle();

    check(captured).length.equals(1);
    check(captured.single.throwable).equals(boom);
    check(captured.single.level).equals(.error);
    check(captured.single.exceptions?.single.stackTrace?.frames.last.function)
        .equals('refresh');
  });

  group('serialized event carries layer and message', () {
    for (final (label, error) in [
      ('with error', Exception('boom')),
      ('message-only', null),
    ]) {
      test(label, () async {
        LogLayer.auth.error('Refresh failed', error: error);
        await settle();

        final Object? sent = jsonDecode(jsonEncode(captured.single.toJson()));
        check(sent)
            .isA<Map<String, Object?>>()['contexts']
            .isA<Map<String, Object?>>()['stratalog']
            .isA<Map<String, Object?>>()
            .deepEquals({'reason': '[Auth] Refresh failed'});
      });
    }
  });

  test('beforeSend receives the reason as a hint', () async {
    LogLayer.auth.error('Refresh failed', error: Exception('boom'));
    await settle();

    check(hints.single.get('reason')).equals('[Auth] Refresh failed');
  });

  test('above-error records are fatal', () async {
    LogLayer.app.wtf('Invariant violated', error: StateError('x'));
    await settle();

    check(captured.single.level).equals(.fatal);
  });

  test('info records become breadcrumbs on the next event', () async {
    LogLayer.network.info('token refreshed', data: {'duration_ms': 12});
    LogLayer.network.error('boom', error: Exception('x'));
    await settle();

    final crumb = (captured.single.breadcrumbs ?? []).singleWhere(
      (b) => b.message == '[Network/info] token refreshed',
    );
    check(crumb.data).isNotNull().deepEquals({'duration_ms': 12});
  });

  test('uninitialized hub no-ops instead of throwing', () async {
    await Sentry.close();
    check(() => LogLayer.app.error('boom', error: Exception('x')))
        .returnsNormally();
  });

  test('a rejected SDK future never surfaces as a zone error', () async {
    await Sentry.init((options) {
      options
        ..dsn = 'https://public@sentry.example.com/1'
        ..beforeSend = ((event, hint) => throw StateError('sdk down'))
        ..beforeBreadcrumb = ((crumb, hint) => throw StateError('sdk down'))
        // The SDK's own documented seam for rethrowing what a user closure
        // throws; without it the hub self-catches and nothing rejects.
        // ignore: invalid_use_of_internal_member
        ..automatedTestMode = true;
    });

    LogLayer.app.error('boom');
    LogLayer.network.info('token refreshed');
    await settle(); // an uncaught error fails the test here
  });
}
