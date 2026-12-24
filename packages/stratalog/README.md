# stratalog

Opinionated structured logging for Dart & Flutter, built on [chirp](https://pub.dev/packages/chirp).

```text
▐ Auth ▌ [warning] 14:03:22.114 • auth_repository.dart:87 • refresh
 ├─ Token refresh slow
 │  Data: {"duration_ms": 132}
```

- **Layer loggers** — nine pre-defined, non-overlapping domains (`LogLayer.network`, `LogLayer.auth`, …), each a `const` value rendering as a colored badge with a matching left gutter. Declare your own the same way: `const payments = LogLayer('Payments', color: Ansi256.springGreen4_29)` — omit `color` for a stable contrast-verified hash pick.
- **Theme-adaptive colors** — every gutter and level hue passes WCAG ≥ 3.0 contrast on solarized light/dark *and* soft-gray light/dark backgrounds; badges are soft [Catppuccin](https://github.com/catppuccin/palette)-derived pastels under near-black text at WCAG AAA (≥ 7.0) on any terminal, custom colors included. Tests enforce both. Red/orange/hot-pink are reserved for severity, so hue always separates *where* from *how bad*.
- **Pluggable crash reporting** — implement the 2-method `CrashReporter` against Crashlytics, Sentry, or anything else; stratalog carries no vendor dependency.
- **Stack taps** — Dio, Drift, gRPC, ConnectRPC, Riverpod, bloc, auto_route, FirebaseAuth, FirebaseAnalytics, Crashlytics and Sentry, each a separate `stratalog_*` package so unused dependencies stay out of your graph.
- Debug builds log via `dart:developer` (no garbled ANSI from the daemon's `print` chunker); release builds emit single-line JSON for pipelines.

## Setup

```dart
void main() {
  configureLogging(crashReporter: const CrashlyticsCrashReporter()); // before runApp
  runApp(const App());
}
```

To completely disable logging in release mode (e.g. if you don't use log pipelines):

```dart
import 'package:chirp/chirp.dart';
import 'package:flutter/foundation.dart';

void main() {
  // A high minLevel drops all records before they're created.
  configureLogging(minLevel: kReleaseMode ? const ChirpLogLevel('off', 9999) : null);
  runApp(const App());
}
```

```dart
LogLayer.auth.info('Session refreshed', data: {'expires_in': 3600});
LogLayer.storage.error('Migration failed', error: e, stackTrace: s);
const payments = LogLayer('Payments'); // declare custom layers once
payments.success('Order captured');
```

## Uncaught errors

Route framework and zone errors through the same pipeline — the record's `Error:`/`Stack Trace:` sections replace Flutter's console dump, and `CrashReporterWriter` forwards `error`+ records to the crash backend with `fatal` derived from the level: `error` reports `fatal: false` (the `recordFlutterError` analogue), `critical`/`wtf` report `fatal: true` (the `recordFlutterFatalError` analogue). So framework errors log at `.error` and zone errors at `.critical` — logging a zone error at `.error` would silently downgrade it to non-fatal:

```dart
FlutterError.onError = (details) {
  if (details.silent) return; // framework-flagged noise (e.g. image load failures)
  LogLayer.ui.error( // .error → fatal: false, matches recordFlutterError
    details.context?.toDescription() ?? 'flutter framework error',
    error: details.exception,
    stackTrace: details.stack,
    data: {if (details.library case final library?) 'library': library},
  );
};
PlatformDispatcher.instance.onError = (error, stackTrace) {
  // .critical → fatal: true, matches recordFlutterFatalError.
  LogLayer.app.critical('uncaught zone error', error: error, stackTrace: stackTrace);
  return true; // handled — suppresses the default "Unhandled exception" dump
};
```

Do **not** forward to `FlutterError.presentError` (or chain the previous handler) after logging, and do not `return false` from `PlatformDispatcher.onError` — either re-prints the same error as the framework's `════ Exception caught by ════` dump, so every uncaught error appears twice. `presentError` only controls console text; the debug red error screen (`ErrorWidget`) is unaffected.

## Copyable payloads

`Network` and `Storage` records render their entire body flush-left at column 0 — message (multi-line SQL included), `Data ▼` JSON, errors, and stack traces all skip the `│` gutter — so a payload or statement copies straight out of the console:

```text
▐ Network ▌ [info] 14:03:22.114 • api_client.dart:87 • fetchUser
← 200 GET https://api.example.com/users/42
Data ▼
{
  "status": 200,
  "body": {"id": 42, "name": "Jane"}
}
```

Elision runs on every layer by default (`ElisionConfig`: 1024-char strings, 32 array items, `keepKeys` verbatim), while `defaultLayerElision` maps `State` to `ElisionConfig.vital` (200-char strings, 8 array items). Network taps omit request/response bodies by default (`logBodies: false`) so large JSON payloads never flood the console; opt in with `logBodies: true` or `ElisionConfig.none` when needed:

```dart
// Restore the gutter everywhere:
configureLogging(debugFormatter: StructuredLogFormatter(rawDataLayers: const {}));

// Drop per-layer elision — the global `elision` budget applies to every layer:
configureLogging(layerElision: const {});

// Opt Network into untruncated payloads:
configureLogging(
  layerElision: {...defaultLayerElision, 'Network': ElisionConfig.none},
);

// Opt a custom layer into raw output:
StructuredLogFormatter(
  rawDataLayers: {...StructuredLogFormatter.defaultRawDataLayers, 'Payments'},
);
```

`layerElision` is not forwarded to the release `JsonLogFormatter` — two-tier design, each sink picks its own budget. To mirror it there: `releaseFormatter: ElidingFormatter.of(const JsonLogFormatter(), const ElisionConfig(), layerElision: defaultLayerElision)`.

## Layers

One crisp home per record — the taxonomy names concerns, not libraries:

| Layer | Owns |
|---|---|
| `app` | app startup, config, DI, business logic — the fallback |
| `state` | state-management transitions (Riverpod/Provider/bloc) |
| `route` | navigation, deep links, guards |
| `ui` | widget/render issues, media, animations |
| `network` | HTTP/WebSocket traffic |
| `storage` | database, prefs, secure storage, files, caches |
| `auth` | sign-in/out, token refresh, session expiry |
| `platform` | Flutter↔OS boundary: channels, plugins, permissions, app lifecycle |
| `analytics` | events dispatched, crash-report forwarding |

There is deliberately no `lifecycle` or `background` layer: an `AppLifecycleState` change *is* a platform signal, and a background task's scheduling logs to `platform` while its work logs to that work's own domain.

## Crash reporting

Ready-made adapters: [`stratalog_crashlytics`](../stratalog_crashlytics) and [`stratalog_sentry`](../stratalog_sentry).

```dart
configureLogging(crashReporter: const CrashlyticsCrashReporter());
// or: configureLogging(crashReporter: const SentryCrashReporter());
```

Any other backend is a 2-method `CrashReporter` implementation away. Return the SDK's future from both methods: `CrashReporterWriter` swallows its rejection, while a future you drop surfaces as an uncaught zone error.

`error`+ records become reports (`critical`/`wtf` → `fatal: true`), `info`+ records become breadcrumbs — message plus the record's structured `data:` map. Tune thresholds or veto expected failures by constructing the writer yourself:

```dart
configureLogging(writers: [
  CrashReporterWriter(const SentryCrashReporter(), shouldReport: (r) => r.error is! Failure),
]);
```

Breadcrumb discipline: breadcrumbs carry RPC method path, status/error codes, durations, entity ids — never message bodies or `toString()` dumps (bodies push user payloads into third-party crash storage, and protobuf name stripping makes them unreadable anyway). The network taps enforce this by keeping bodies out of release records by default — see their `logBodies`.

## Integrations

Each lives in its own package, so its dependency stays out of your graph:

```dart
// stratalog_dio
dio.interceptors.add(LoggerDioInterceptor()); // add FIRST

// stratalog_drift
AppDatabase(executor.interceptWith(LoggerQueryInterceptor()));

// stratalog_grpc
FooServiceClient(channel, interceptors: [LoggerGrpcInterceptor()]);

// stratalog_connectrpc — Connect / gRPC / gRPC-Web protocols
Transport(..., interceptors: [loggerConnectInterceptor()]);

// stratalog_riverpod
ProviderScope(observers: [const RiverpodLogger()], child: app);

// stratalog_bloc
Bloc.observer = const BlocLogger();

// stratalog_auto_route
router.config(navigatorObservers: () => [AppRouterObserver()]);

// stratalog_firebase_auth — OAuth2 providers (Google/Apple/OIDC) included
FirebaseAuthLogger(FirebaseAuth.instance).attach();

// stratalog_firebase_analytics
final analytics = LoggerAnalytics(FirebaseAnalytics.instance);
```

## Changing colors

Custom layers carry their color at the declaration (`LogLayer('Payments', color: …)`); `configureLogging(domainColors: {'Auth': …})` overlays the pre-defined ones. Before picking a color, sweep candidates with `dart run tool/contrast_report.dart` — `flutter test` fails if a palette color drops below 3.0 contrast on any target background. Badges need no pick: `LogPalette.badgeFor` lifts any color to a pastel of its hue that keeps badge text at ≥ 7.0.
