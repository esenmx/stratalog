import 'package:riverpod/experimental/mutation.dart';
import 'package:riverpod/riverpod.dart';
import 'package:stratalog/stratalog.dart';

/// Central Riverpod observability.
/// Implements all observer hooks, printing clear transitions and full
/// `Mutation` lifecycle events with structured properties.
///
/// ```dart
/// ProviderScope(observers: [RiverpodLogger()], child: app)
/// ```
final class const RiverpodLogger({
  /// Destination layer.
  final LogLayer logger = .state,

  /// State `toString()`s beyond this length are ellipsized — a fat entity
  /// list rebuilding every frame must not drown the console. Set `null` to
  /// disable.
  final int? maxValueLength = 800,
}) extends ProviderObserver {
  /// Logs observer events to [logger], typically `LogLayer.state`.
  this;

  @override
  void didAddProvider(ProviderObserverContext context, Object? value) {
    logger.trace('✚ add ${_name(context)} | initial: ${_short(value)}');
  }

  @override
  void didUpdateProvider(
    ProviderObserverContext context,
    Object? previousValue,
    Object? newValue,
  ) {
    logger.trace(
      '↻ update ${_name(context)} | '
      '${_short(previousValue)} ➔ ${_short(newValue)}',
    );
  }

  @override
  void didDisposeProvider(ProviderObserverContext context) {
    logger.trace('⊘ dispose ${_name(context)}');
  }

  @override
  void providerDidFail(
    ProviderObserverContext context,
    Object error,
    StackTrace stackTrace,
  ) {
    logger.failure('✗ ${_name(context)}', error, stackTrace);
  }

  @override
  void mutationStart(
    ProviderObserverContext context,
    Mutation<Object?> mutation,
  ) {
    logger.trace(_line(context, 'start', mutation));
  }

  @override
  void mutationSuccess(
    ProviderObserverContext context,
    Mutation<Object?> mutation,
    Object? result,
  ) {
    logger.trace('${_line(context, 'success', mutation)} ➔ ${_short(result)}');
  }

  @override
  void mutationError(
    ProviderObserverContext context,
    Mutation<Object?> mutation,
    Object error,
    StackTrace stackTrace,
  ) {
    logger.failure(_line(context, 'error', mutation), error, stackTrace);
  }

  @override
  void mutationReset(
    ProviderObserverContext context,
    Mutation<Object?> mutation,
  ) {
    logger.trace(_line(context, 'reset', mutation));
  }

  static String _name(ProviderObserverContext context) =>
      context.provider.name ?? '${context.provider.runtimeType}';

  static String _line(
    ProviderObserverContext context,
    String phase,
    Mutation<Object?> mutation,
  ) {
    final label = mutation.label ?? mutation.runtimeType;
    final key = mutation.key;
    final target = key != null ? '$label(key: $key)' : '$label';
    return '⚡ ${_name(context)} | mutation $phase: $target';
  }

  String _short(Object? value) => clipString('$value', maxValueLength);
}
