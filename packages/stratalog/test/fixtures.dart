import 'dart:typed_data';

import 'package:chirp/chirp.dart';

/// A record at a fixed UTC instant (strata's `record_v1.json` and
/// `wire_v1.json` depend on it).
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

/// Leaves both sinks must encode, each with the JSON value it comes out as.
final jsonLeafCases = <String, (Object?, Object?)>{
  'NaN': (double.nan, 'NaN'),
  'infinity': (double.infinity, 'Infinity'),
  'blob': (Uint8List(3), '<3-byte blob elided>'),
  'set': ({'a'}, ['a']),
  'object': (const Duration(seconds: 1), '0:00:01.000000'),
  'throwing toString': (ThrowsOnToString(), '<unencodable: ThrowsOnToString>'),
};
