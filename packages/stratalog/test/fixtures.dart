import 'package:chirp/chirp.dart';

/// A record at a fixed UTC instant (`record_v1.json` depends on it).
LogRecord record({
  Object? message = 'm',
  ChirpLogLevel level = .info,
  String? loggerName,
  Map<String, Object?>? data,
  Object? error,
  StackTrace? stackTrace,
  StackTrace? caller,
}) {
  final at = DateTime.utc(2026, 1, 2, 3, 4, 5, 678);
  return LogRecord(
    message: message,
    timestamp: at,
    wallClock: at,
    level: level,
    loggerName: loggerName,
    data: data,
    error: error,
    stackTrace: stackTrace,
    caller: caller,
  );
}

/// A payload whose `toString` throws.
final class ThrowsOnToString {
  @override
  String toString() => throw StateError('poison');
}
