import 'dart:async';

import 'package:checks/checks.dart';
import 'package:chirp/chirp.dart';
import 'package:grpc/grpc.dart';
import 'package:protobuf/protobuf.dart';
import 'package:protobuf/well_known_types/google/protobuf/struct.pb.dart';
import 'package:stratalog_grpc/stratalog_grpc.dart';
import 'package:test/test.dart';

/// Hand-rolled proto — no protoc: credential-like fields at the top level, in
/// a nested message, in a repeated message, as map-field keys and in a Struct.
final class _Credentials extends GeneratedMessage {
  new();

  factory fromBuffer(List<int> bytes) => _Credentials()..mergeFromBuffer(bytes);

  factory fromJson(Map<String, Object?> json) =>
      _Credentials()..mergeFromProto3Json(json);

  static final BuilderInfo _info =
      BuilderInfo('test.Credentials', createEmptyInstance: _Credentials.new)
        ..aOS(1, 'user')
        ..aOS(2, 'password')
        ..aOS(3, 'newPassword', protoName: 'new_password')
        ..aOS(4, 'apiKey', protoName: 'api_key')
        ..aOM<_Credentials>(5, 'inner', subBuilder: _Credentials.new)
        ..pPM<_Credentials>(6, 'history', subBuilder: _Credentials.new)
        ..m<String, String>(
          7,
          'labels',
          entryClassName: 'test.Credentials.LabelsEntry',
          keyFieldType: PbFieldType.OS,
          valueFieldType: PbFieldType.OS,
          packageName: const PackageName('test'),
        )
        ..aOM<Struct>(8, 'extra', subBuilder: Struct.new)
        ..hasRequiredFields = false;

  @override
  BuilderInfo get info_ => _info;

  @override
  _Credentials createEmptyInstance() => _Credentials();

  @override
  _Credentials clone() => _Credentials()..mergeFromMessage(this);
}

/// A non-protobuf message whose `toString` throws.
final class _Unprintable {
  @override
  String toString() => throw StateError('poison');
}

ServiceMethod<List<int>, List<int>> _bytesMethod(
  String name,
  Function handler, {
  bool streamsRequest = false,
  bool streamsResponse = false,
}) => ServiceMethod(
  name,
  handler,
  streamsRequest,
  streamsResponse,
  (bytes) => bytes,
  (value) => value,
);

ClientMethod<List<int>, List<int>> _call(String path) =>
    ClientMethod(path, (value) => value, (bytes) => bytes);

/// Hand-rolled echo service — no protoc: payloads are raw bytes.
final class _EchoService extends Service {
  new() {
    $addMethod(_bytesMethod('Echo', _echo));
    $addMethod(_bytesMethod('Boom', _boom));
    $addMethod(
      ServiceMethod<_Credentials, _Credentials>(
        'EchoCredentials',
        _echoCredentials,
        false,
        false,
        _Credentials.fromBuffer,
        (value) => value.writeToBuffer(),
      ),
    );
  }

  @override
  String get $name => 'test.Echo';

  Future<List<int>> _echo(ServiceCall call, Future<List<int>> request) =>
      request;

  Future<List<int>> _boom(ServiceCall call, Future<List<int>> request) async {
    final bytes = await request;
    if (bytes case [1]) {
      final auth = call.clientMetadata?['authorization'] ?? '';
      throw GrpcError.unauthenticated('invalid token $auth');
    }
    throw const GrpcError.custom(StatusCode.notFound, 'missing', null, null, {
      'error-code': 'geo.404',
      'set-cookie': 'sid=secret-session',
    });
  }

  Future<_Credentials> _echoCredentials(
    ServiceCall call,
    Future<_Credentials> request,
  ) => request;
}

final class _EchoClient(
  // ignore: matching_super_parameters -- Client's positional is `_channel`
  ClientChannel super.channel, {
  super.interceptors,
}) extends Client {
  static final _echoCredentials = ClientMethod<_Credentials, _Credentials>(
    '/test.Echo/EchoCredentials',
    (value) => value.writeToBuffer(),
    _Credentials.fromBuffer,
  );

  ResponseFuture<List<int>> echo(List<int> request, {CallOptions? options}) =>
      $createUnaryCall(_call('/test.Echo/Echo'), request, options: options);

  ResponseFuture<List<int>> boom(List<int> request, {CallOptions? options}) =>
      $createUnaryCall(_call('/test.Echo/Boom'), request, options: options);

  ResponseFuture<_Credentials> echoCredentials(_Credentials request) =>
      $createUnaryCall(_echoCredentials, request);

  ResponseFuture<_Unprintable> echoUnprintable() => $createUnaryCall(
    ClientMethod('/test.Echo/Echo', (_) => [0], (_) => _Unprintable()),
    _Unprintable(),
  );
}

final class _StreamService extends Service {
  new() {
    $addMethod(_bytesMethod('BoomStream', _boomStream, streamsResponse: true));
    $addMethod(_bytesMethod('FineStream', _fineStream, streamsResponse: true));
    $addMethod(_bytesMethod('TickStream', _tickStream, streamsResponse: true));
    $addMethod(_bytesMethod('Collect', _collect, streamsRequest: true));
    $addMethod(_bytesMethod('CollectBoom', _collectBoom, streamsRequest: true));
  }

  @override
  String get $name => 'test.Stream';

  Stream<List<int>> _boomStream(
    ServiceCall call,
    Future<List<int>> request,
  ) async* {
    await request;
    yield [1];
    throw const GrpcError.custom(StatusCode.notFound, 'missing', null, null, {
      'error-code': 'geo.404',
      'set-cookie': 'sid=secret-session',
    });
  }

  Stream<List<int>> _fineStream(
    ServiceCall call,
    Future<List<int>> request,
  ) async* {
    await request;
    yield [1];
    yield [2];
  }

  Stream<List<int>> _tickStream(
    ServiceCall call,
    Future<List<int>> request,
  ) async* {
    await request;
    var tick = 0;
    while (true) {
      yield [tick++];
      await Future<void>.delayed(const Duration(milliseconds: 5));
    }
  }

  Future<List<int>> _collect(
    ServiceCall call,
    Stream<List<int>> requests,
  ) async => [await requests.length];

  Future<List<int>> _collectBoom(
    ServiceCall call,
    Stream<List<int>> requests,
  ) async {
    await requests.drain<void>();
    throw const GrpcError.custom(
      StatusCode.resourceExhausted,
      'overflow',
      null,
      null,
      {'error-code': 'geo.507', 'set-cookie': 'sid=secret-session'},
    );
  }
}

final class _StreamClient(
  // ignore: matching_super_parameters -- Client's positional is `_channel`
  ClientChannel super.channel, {
  super.interceptors,
}) extends Client {
  ResponseStream<List<int>> boomStream(List<int> request) =>
      $createStreamingCall(_call('/test.Stream/BoomStream'), .value(request));

  ResponseStream<List<int>> fineStream(
    List<int> request, {
    CallOptions? options,
  }) => $createStreamingCall(
    _call('/test.Stream/FineStream'),
    .value(request),
    options: options,
  );

  ResponseStream<List<int>> tickStream(List<int> request) =>
      $createStreamingCall(_call('/test.Stream/TickStream'), .value(request));

  // Mirrors the protoc-generated client-streaming stub shape: the streaming
  // interceptor seam, consumed through `.single`.
  ResponseFuture<List<int>> collect(Stream<List<int>> requests) =>
      $createStreamingCall(_call('/test.Stream/Collect'), requests).single;

  ResponseFuture<List<int>> collectBoom(Stream<List<int>> requests) =>
      $createStreamingCall(_call('/test.Stream/CollectBoom'), requests).single;
}

final class _RejectedCall<Q, R>(
  ClientMethod<Q, R> method,
  CallOptions options,
  final Object _error,
) extends ClientCall<Q, R> {
  this : super(method, const .empty(), options);

  @override
  Stream<R> get response => .error(_error);
}

final class _RejectingInterceptor(final Object _error)
    extends ClientInterceptor {
  @override
  ResponseFuture<R> interceptUnary<Q, R>(
    ClientMethod<Q, R> method,
    Q request,
    CallOptions options,
    ClientUnaryInvoker<Q, R> invoker,
  ) => ResponseFuture(_RejectedCall(method, options, _error));

  @override
  ResponseStream<R> interceptStreaming<Q, R>(
    ClientMethod<Q, R> method,
    Stream<Q> requests,
    CallOptions options,
    ClientStreamingInvoker<Q, R> invoker,
  ) => ResponseStream(_RejectedCall(method, options, _error));
}

extension on Subject<LogRecord> {
  void withholds(String secret) => has(
    (r) => '${r.message} ${r.data} ${r.error}',
    'rendered record',
  ).not((it) => it.contains(secret));

  // A peer failure the tap logs: warning, code, message and error-code
  // trailer kept, everything else (trailers, cookies) stripped.
  void isStrippedFailure(String code, String message, String errorCode) {
    has((r) => r.level, 'level').equals(.warning);
    has((r) => r.data['error_code'], 'error_code').equals(errorCode);
    has((r) => r.stackTrace, 'stackTrace').isNotNull();
    withholds('secret-session');
    has((r) => r.error, 'error').isA<GrpcError>()
      ..has((e) => e.codeName, 'codeName').equals(code)
      ..has((e) => e.message, 'message').equals(message)
      ..has((e) => e.trailers, 'trailers').isNotNull().isEmpty();
  }
}

extension on Subject<GrpcError> {
  // The caller's error is the original, not the stripped copy the tap logs.
  void keepsTrailers() =>
      has((e) => e.trailers, 'trailers').isNotNull().containsKey('set-cookie');
}

extension on Subject<Object?> {
  Subject<String?> get grpcMessage =>
      has((e) => e is GrpcError ? e.message : null, 'GrpcError message');
}

void main() {
  late List<LogRecord> records;
  late Server server;
  late ClientChannel channel;
  late _EchoClient client;

  setUp(() async {
    records = [];
    Chirp.root = ChirpLogger().addWriter(DelegatedChirpWriter(records.add));
    addTearDown(() => Chirp.root = null);

    server = .create(services: [_EchoService(), _StreamService()]);
    addTearDown(server.shutdown);
    // Not 'localhost': that listens on its first address only (::1 on macOS)
    // but connects to 127.0.0.1 first, where another program may own the port.
    await server.serve(address: '127.0.0.1', port: 0);
    channel = ClientChannel(
      '127.0.0.1',
      port: server.port!,
      options: const ChannelOptions(credentials: .insecure()),
    );
    addTearDown(channel.shutdown);
    client = _EchoClient(channel, interceptors: [LoggerGrpcInterceptor()]);
  });

  // A client whose call fails with [error] after [tap] has seen it.
  _EchoClient rejectingClient(Object error, [LoggerGrpcInterceptor? tap]) =>
      _EchoClient(
        channel,
        interceptors: [
          tap ?? LoggerGrpcInterceptor(),
          _RejectingInterceptor(error),
        ],
      );

  Future<void> settle() =>
      Future<void>.delayed(const Duration(milliseconds: 50));

  test('unary success logs request and OK with duration', () async {
    final reply = await client.echo([1, 2, 3]);
    await settle();

    check(reply).deepEquals([1, 2, 3]);
    check(records.map((r) => '${r.message}'))
        .deepEquals(['→ /test.Echo/Echo', '← OK /test.Echo/Echo']);
    check(records.map((r) => r.level)).every((it) => it.equals(.trace));
    check(records.last.data['duration_ms']).isA<int>();
  });

  test('throwing writer in the unary side listener never reaches the zone — '
      'caller still gets the reply', () async {
    // Throws on outcome records only — the ingress `→` log runs
    // synchronously inside the caller's invocation and would fail the call.
    Chirp.root = ChirpLogger().addWriter(
      DelegatedChirpWriter((record) {
        if ('${record.message}'.startsWith('→')) return;
        throw StateError('sink down');
      }),
    );
    final zoneErrors = <Object>[];

    // The side-listener future is created inside this guarded zone; under
    // `unawaited` its error would surface here as an unhandled zone error.
    final reply = await runZonedGuarded(
      () => client.echo([7]),
      (error, _) => zoneErrors.add(error),
    )!;
    await settle();

    check(reply).deepEquals([7]);
    check(zoneErrors).isEmpty();
  });

  test('failure logs status, error-code trailer, and still throws', () async {
    await check(client.boom([0])).throws<GrpcError>((it) => it.keepsTrailers());
    await settle();

    final record = records.last;
    check('${record.message}').equals('✗ NOT_FOUND /test.Echo/Boom');
    check(record.data['duration_ms']).isA<int>();
    check(record).isStrippedFailure('NOT_FOUND', 'missing', 'geo.404');
    check(record.error).isA<GrpcError>()
      ..has((e) => e.details, 'details').isNull()
      ..has((e) => e.rawResponse, 'rawResponse').isNull();
  });

  test('a custom errorCodeTrailer is logged as error_code, the default key '
      'ignored', () async {
    final rejecting = rejectingClient(
      const GrpcError.custom(StatusCode.notFound, 'missing', null, null, {
        'x-app-code': 'app.404',
        'error-code': 'geo.404',
      }),
      LoggerGrpcInterceptor(errorCodeTrailer: 'x-app-code'),
    );

    await check(rejecting.echo([0])).throws<GrpcError>();
    await settle();

    check(records.last.data['error_code']).equals('app.404');
  });

  test('unary cancel logs a cancelled line at trace, never warning', () async {
    final call = client.echo([0]);
    await call.cancel();
    await check(call).throws<GrpcError>(
      (it) => it.has((e) => e.code, 'code').equals(StatusCode.cancelled),
    );
    await settle();

    check(records.map((r) => '${r.message}'))
        .deepEquals(['→ /test.Echo/Echo', '→ cancelled /test.Echo/Echo']);
    check(records.last.level).equals(.trace);
  });

  test('large message lands in record data verbatim when logBodies is true — '
      'no clipping', () async {
    final bodyClient = _EchoClient(
      channel,
      interceptors: [LoggerGrpcInterceptor(logBodies: true)],
    );
    // Fresh copy per use — comparing the logged body against the instance
    // handed to the client would pass even if the producer clipped it in place.
    Map<String, Object?> body() => {
      'user': 'a' * 5000,
      'history': [
        for (var i = 0; i < 150; i++) {'user': 'item_$i'},
      ],
    };

    final reply = await bodyClient.echoCredentials(.fromJson(body()));
    await settle();

    check(reply).equals(.fromJson(body()));
    check(records.first.data['request_body']! as Map<String, Object?>)
        .deepEquals(body());
    check(records.last.data['response_body']! as Map<String, Object?>)
        .deepEquals(body());
  });

  test('logBodies defaults to false and pins the release shape — no body keys '
      'ever', () async {
    await client.echoCredentials(.fromJson({'user': 'user-payload'}));
    await check(client.boom([0])).throws<GrpcError>();
    await settle();

    check(records.map((r) => '${r.message}')).deepEquals([
      '→ /test.Echo/EchoCredentials',
      '← OK /test.Echo/EchoCredentials',
      '→ /test.Echo/Boom',
      '✗ NOT_FOUND /test.Echo/Boom',
    ]);
    // The release contract: only method path, status, error-code trailer,
    // duration, and metadata — a future tap change reintroducing body dumps
    // must fail here.
    final keys = records.expand((r) => r.data.keys).toSet();
    check(keys.difference({'metadata', 'duration_ms', 'error_code'})).isEmpty();
    check(records.map((r) => '${r.message} ${r.data} ${r.error}').join('\n'))
        .not((it) => it.contains('user-payload'));
  });

  test('protoLogShape under name stripping is the tag-keyed map', () {
    final message = _Credentials.fromJson({
      'user': 'hi',
      'history': [
        {'user': 'a'},
      ],
    });

    check(protoLogShape(message, namesStripped: true))
        .isA<Map<String, Object?>>()
        .deepEquals({
          '1': 'hi',
          '6': [
            {'1': 'a'},
          ],
        });
  });

  for (final (name, tap, metadata, want) in [
    (
      'sensitive metadata masked by default, unlisted dropped, allowlisted '
          'kept',
      LoggerGrpcInterceptor(),
      {
        'Authorization': 'Bearer secret-token',
        'x-request-id': 'r1',
        'x-internal-envelope': 'noise',
      },
      {'authorization': '***', 'x-request-id': 'r1'},
    ),
    (
      'custom sensitiveMetadata and metadataAllowlist match regardless of '
          'caller casing',
      LoggerGrpcInterceptor(
        sensitiveMetadata: {'X-Firebase-AppCheck'},
        metadataAllowlist: {'X-Trace-Id'},
      ),
      {'x-firebase-appcheck': 'secret-appcheck', 'x-trace-id': 'tr-42'},
      {'x-firebase-appcheck': '***', 'x-trace-id': 'tr-42'},
    ),
    (
      'sensitive metadata verbatim when opted out',
      LoggerGrpcInterceptor(maskSensitiveValues: false),
      {'authorization': 'Bearer secret-token'},
      {'authorization': 'Bearer secret-token'},
    ),
  ]) {
    test(name, () async {
      await _EchoClient(
        channel,
        interceptors: [tap],
      ).echo([0], options: CallOptions(metadata: metadata));
      await settle();

      check(records.map((r) => '${r.message}'))
          .deepEquals(['→ /test.Echo/Echo', '← OK /test.Echo/Echo']);
      check(records.first.data).deepEquals({'metadata': want});
      check(records.last.data.keys).deepEquals(['duration_ms']);
    });
  }

  for (final (kind, arrow, path, call)
      in <
        (
          String,
          String,
          String,
          Future<void> Function(List<ClientInterceptor>, CallOptions),
        )
      >[
        (
          'unary',
          '→',
          '/test.Echo/Echo',
          (tap, options) => _EchoClient(
            channel,
            interceptors: tap,
          ).echo([0], options: options),
        ),
        (
          'stream',
          '⇄',
          '/test.Stream/FineStream',
          (tap, options) => _StreamClient(
            channel,
            interceptors: tap,
          ).fineStream([0], options: options).toList(),
        ),
      ]) {
    test('$kind non-ASCII sensitive value: the peer resets the stream, the '
        'value stays masked', () async {
      await check(
        call([
          LoggerGrpcInterceptor(),
        ], CallOptions(metadata: {'authorization': 'Bearer sécret-token'})),
      ).throws<GrpcError>();
      await settle();

      check(records.map((r) => '${r.message}'))
          .deepEquals(['$arrow $path', '✗ UNKNOWN $path']);
      check(records.first.data['metadata'])
          .isA<Map<String, Object?>>()
          .deepEquals({'authorization': '***'});
      for (final record in records) {
        check(record).withholds('sécret');
      }
    });

    for (final (type, error) in <(String, Object)>[
      ('FormatException', const FormatException('"Bearer secret-token"')),
      ('ArgumentError', ArgumentError.value('Bearer secret-token', 'value')),
    ]) {
      test('$kind $type failure is attached as its type alone, '
          'even for a value the logger never saw — the caller keeps the '
          'original', () async {
        await check(
          call([
            LoggerGrpcInterceptor(),
            _RejectingInterceptor(error),
          ], CallOptions()),
        ).throws<Object>((it) => it.identicalTo(error));
        await settle();

        final record = records.last;
        check('${record.message}').equals('✗ - $path');
        check(record).withholds('secret-token');
        check(record.error).equals(type);
      });
    }
  }

  test('other non-GrpcError failure is attached as its first line, withheld '
      'values masked longest first before the cut', () async {
    final error = StateError('rejected "Bearer secret\n-token"');
    final rejecting = rejectingClient(error);

    await check(
      rejecting.echo(
        [0],
        options: CallOptions(
          metadata: {
            'x-api-key': 'Bearer secret',
            'authorization': 'Bearer secret\n-token',
          },
        ),
      ),
    ).throws<StateError>((it) => it.identicalTo(error));
    await settle();

    final record = records.last;
    check(record).withholds('secret');
    check(record.error).equals('StateError: Bad state: rejected "***"');
  });

  for (final (name, metadata) in [
    (
      'a server status keeps its text when it contains an unlisted metadata '
          'value',
      {'x-flag': 'ss'},
    ),
    ('short sensitive metadata leaves peer status intact', {'x-api-key': 'ss'}),
  ]) {
    test(name, () async {
      await check(client.boom([0], options: CallOptions(metadata: metadata)))
          .throws<GrpcError>();
      await settle();

      check(records.last.error).grpcMessage.equals('missing');
    });
  }

  const credentialUrl = 'https://auth.example.com/cb?access_token=secret-token';
  final longText = 'upstream $credentialUrl ${'x' * 300}\n#0 at';
  for (final (kind, error, clip) in <(String, Object, String)>[
    ('peer status', GrpcError.unknown(longText), '…(+98 chars)'),
    ('non-GrpcError failure', StateError(longText), '…(+109 chars)'),
  ]) {
    test('$kind masks a redactKeys query value and clips at 256', () async {
      await check(rejectingClient(error).echo([0]))
          .throws<Object>((it) => it.identicalTo(error));
      await settle();

      final record = records.last;
      check(record).withholds('secret-token');
      check(record).withholds('#0 at');
      check('${record.error}')
        ..contains('access_token=***')
        ..contains(clip);
      check(record.data.keys).deepEquals(['duration_ms']);
    });
  }

  for (final (name, metadata, throwError, want) in [
    (
      'a call-setup failure masks a sensitive value of any length — peer '
          'statuses spare short ones',
      {'x-api-key': 'tok'},
      () => throw StateError('refresh failed for "tok"'),
      'Bad state: refresh failed for "***"',
    ),
    (
      'a call-setup failure is clipped at 256 characters',
      <String, String>{},
      () => throw StateError('x' * 300),
      'Bad state: ${'x' * 226}…(+74 chars)',
    ),
    (
      'call-setup ArgumentError from MetadataProvider withholds unseen token '
          'and strips multiline source',
      <String, String>{},
      () => throw ArgumentError.value(
        'Bearer provider-secret',
        'value',
        'Contains invalid characters',
      ),
      'ArgumentError',
    ),
    (
      'call-setup FormatException from MetadataProvider withholds unseen token '
          'and strips multiline source',
      <String, String>{},
      () => throw const FormatException(
        'Invalid HTTP header field value',
        'Bearer provider-secret\nextra-line-secret',
      ),
      'FormatException',
    ),
  ]) {
    test(name, () async {
      await check(
        client.echo(
          [0],
          options: CallOptions(
            metadata: metadata,
            providers: [(_, _) => throwError()],
          ),
        ),
      ).throws<GrpcError>();
      await settle();

      final record = records.last;
      check(record).withholds('provider-secret');
      check(record).withholds('extra-line-secret');
      check(record.error).grpcMessage.equals('Error making call: $want');
    });
  }

  test('peer status masks echoed sensitive metadata token', () async {
    await check(
      client.boom(
        [1],
        options: CallOptions(
          // grpc sends values trimmed: the echo carries no newline.
          metadata: {'authorization': 'Bearer echoed-peer-secret\n'},
        ),
      ),
    ).throws<GrpcError>(
      (it) => it.grpcMessage.isNotNull().contains('echoed-peer-secret'),
    );
    await settle();

    final record = records.last;
    check(record).withholds('echoed-peer-secret');
    check(record.error).grpcMessage.equals('invalid token ***');
  });

  test('a name added to both metadata sets later is masked', () async {
    final allowlist = <String>{};
    final sensitive = <String>{};
    final client = _EchoClient(
      channel,
      interceptors: [
        LoggerGrpcInterceptor(
          metadataAllowlist: allowlist,
          sensitiveMetadata: sensitive,
        ),
      ],
    );
    allowlist.add('x-token');
    sensitive.add('x-token');

    await client.echo([
      0,
    ], options: CallOptions(metadata: {'x-token': 's3cret'}));
    await settle();

    check(records.first.data).deepEquals({
      'metadata': {'x-token': '***'},
    });
  });

  test('a mixed-case sensitiveMetadata entry masks error text too', () async {
    final rejecting = rejectingClient(
      StateError('rejected "tok"'),
      LoggerGrpcInterceptor(sensitiveMetadata: {'X-Token'}),
    );

    await check(
      rejecting.echo([0], options: CallOptions(metadata: {'X-TOKEN': 'tok'})),
    ).throws<StateError>();
    await settle();

    check(records.last.error).equals('StateError: Bad state: rejected "***"');
  });

  group('logged bodies with logBodies on:', () {
    final credentials = <String, Object?>{
      'user': 'ada',
      'password': 'hunter2',
      'inner': {
        'user': 'bob',
        'newPassword': 'n-secret',
        'inner': {'user': 'cy', 'apiKey': 'k-secret'},
      },
      'history': [
        {'user': 'h1', 'password': 'p-secret'},
        {'user': 'h2', 'apiKey': 'k2-secret'},
      ],
      'labels': {
        'new_password': 'l1-secret',
        'NEW-PASSWORD': 'l2-secret',
        'region': 'eu',
      },
      'extra': {
        'clientSecret': 's-secret',
        'nested': {'pin': '0000', 'ok': true},
        'cards': [
          {'cvv': '999', 'brand': 'visa'},
        ],
        'secret': {'deep': 'whole-value'},
      },
    };
    final defaultsMasked = <String, Object?>{
      'user': 'ada',
      'password': '***',
      'inner': {
        'user': 'bob',
        'newPassword': '***',
        'inner': {'user': 'cy', 'apiKey': '***'},
      },
      'history': [
        {'user': 'h1', 'password': '***'},
        {'user': 'h2', 'apiKey': '***'},
      ],
      'labels': {'new_password': '***', 'NEW-PASSWORD': '***', 'region': 'eu'},
      'extra': {
        'clientSecret': '***',
        'nested': {'pin': '***', 'ok': true},
        'cards': [
          {'cvv': '***', 'brand': 'visa'},
        ],
        'secret': '***',
      },
    };
    final newPasswordMasked = <String, Object?>{
      ...credentials,
      'inner': {
        'user': 'bob',
        'newPassword': '***',
        'inner': {'user': 'cy', 'apiKey': 'k-secret'},
      },
      'labels': {'new_password': '***', 'NEW-PASSWORD': '***', 'region': 'eu'},
    };
    Future<void> sendCredentials(_EchoClient client) =>
        client.echoCredentials(.fromJson(credentials));
    Future<void> sendBytes(_EchoClient client) => client.echo([1, 2, 3]);
    Future<void> sendUnserializable(_EchoClient client) =>
        client.echoCredentials(
          _Credentials()..setField(8, Struct()..fields['kindless'] = Value()),
        );
    Future<void> sendUnprintable(_EchoClient client) =>
        client.echoUnprintable();

    for (final (name, tap, send, want) in [
      (
        'default keys masked at any depth',
        LoggerGrpcInterceptor(logBodies: true),
        sendCredentials,
        defaultsMasked,
      ),
      (
        'keys stay masked with maskSensitiveValues off',
        LoggerGrpcInterceptor(logBodies: true, maskSensitiveValues: false),
        sendCredentials,
        defaultsMasked,
      ),
      (
        'a custom key matches ignoring case, _ and -',
        LoggerGrpcInterceptor(logBodies: true, redactKeys: {'NEW-PASSWORD'}),
        sendCredentials,
        newPasswordMasked,
      ),
      (
        'an empty redactKeys logs verbatim',
        LoggerGrpcInterceptor(logBodies: true, redactKeys: {}),
        sendCredentials,
        credentials,
      ),
      (
        'a matched method path drops the body',
        LoggerGrpcInterceptor(
          logBodies: true,
          redactBodyPaths: {'Echo/EchoCred'},
        ),
        sendCredentials,
        '*** redacted body ***',
      ),
      (
        'a service prefix drops a non-protobuf body',
        LoggerGrpcInterceptor(
          logBodies: true,
          redactBodyPaths: {'/test.Echo/'},
        ),
        sendBytes,
        '*** redacted body ***',
      ),
      (
        'an unmatched method path keeps the body',
        LoggerGrpcInterceptor(
          logBodies: true,
          redactBodyPaths: {'/test.Echo/Boom'},
        ),
        sendCredentials,
        defaultsMasked,
      ),
      (
        'a body proto3 JSON rejects logs a placeholder, the call goes through',
        LoggerGrpcInterceptor(logBodies: true),
        sendUnserializable,
        '<unloggable body: ArgumentError>',
      ),
      (
        'a throwing toString logs a placeholder, the call goes through',
        LoggerGrpcInterceptor(logBodies: true),
        sendUnprintable,
        '<unloggable body: StateError>',
      ),
    ]) {
      test('$name — request and response', () async {
        final tapped = _EchoClient(channel, interceptors: [tap]);
        await send(tapped);
        await settle();

        check(records.map((r) => r.data['request_body']).nonNulls)
            .deepEquals([want]);
        check(records.map((r) => r.data['response_body']).nonNulls)
            .deepEquals([want]);
      });
    }
  });

  group('streaming', () {
    late _StreamClient client;

    setUp(
      () => client = _StreamClient(
        channel,
        interceptors: [LoggerGrpcInterceptor()],
      ),
    );

    test('failed stream logs warning with status, not done', () async {
      final responses = client.boomStream([0]);
      await check(responses.toList())
          .throws<GrpcError>((it) => it.keepsTrailers());
      await settle();

      check(records.map((r) => '${r.message}')).deepEquals([
        '⇄ /test.Stream/BoomStream',
        '✗ NOT_FOUND /test.Stream/BoomStream',
      ]);
      check(records.last).isStrippedFailure('NOT_FOUND', 'missing', 'geo.404');
    });

    test('clean stream logs the done line exactly once', () async {
      final responses = client.fineStream([
        0,
      ], options: CallOptions(metadata: {'cookie': 'sid=secret'}));
      final values = await responses.toList();
      check(await responses.trailers).containsKey('grpc-status');
      await settle();

      check(values).deepEquals([
        [1],
        [2],
      ]);
      check(records.map((r) => '${r.message}')).deepEquals([
        '⇄ /test.Stream/FineStream',
        '⇄ done /test.Stream/FineStream',
      ]);
      check(records.map((r) => r.level)).every((it) => it.equals(.trace));
      check(records.last.data.keys).deepEquals(['duration_ms']);
      check(records.last.data['duration_ms']).isA<int>();
    });

    test('subscription cancel logs a cancelled line, never done', () async {
      await for (final value in client.tickStream([0])) {
        check(value).deepEquals([0]);
        break;
      }
      await settle();

      check(records.map((r) => '${r.message}')).deepEquals([
        '⇄ /test.Stream/TickStream',
        '⇄ cancelled /test.Stream/TickStream',
      ]);
      check(records.last.level).equals(.trace);
    });

    test('call cancel logs a cancelled line once — the CANCELLED error still '
        'reaches the caller unlogged', () async {
      final responses = client.tickStream([0]);
      final errors = <Object>[];
      final subscription = responses.listen(
        null,
        onError: errors.add,
        cancelOnError: false,
      );
      await responses.headers;
      await responses.cancel();
      await settle();
      await subscription.cancel();

      check(errors).length.equals(1);
      check(errors.single)
          .isA<GrpcError>()
          .has((e) => e.code, 'code')
          .equals(StatusCode.cancelled);
      check(records.map((r) => '${r.message}')).deepEquals([
        '⇄ /test.Stream/TickStream',
        '⇄ cancelled /test.Stream/TickStream',
      ]);
    });

    test('client-streaming single logs the done line once', () async {
      final reply = await client.collect(
        .fromIterable([
          [1],
          [2],
          [3],
        ]),
      );
      await settle();

      check(reply).deepEquals([3]);
      check(
        records.map((r) => '${r.message}'),
      ).deepEquals(['⇄ /test.Stream/Collect', '⇄ done /test.Stream/Collect']);
    });

    test('client-streaming single logs the failure once with status', () async {
      await check(client.collectBoom(.value([0])))
          .throws<GrpcError>((it) => it.keepsTrailers());
      await settle();

      check(records.map((r) => '${r.message}')).deepEquals([
        '⇄ /test.Stream/CollectBoom',
        '✗ RESOURCE_EXHAUSTED /test.Stream/CollectBoom',
      ]);
      check(records.last)
          .isStrippedFailure('RESOURCE_EXHAUSTED', 'overflow', 'geo.507');
    });

    test('cancelling client-streaming single logs cancelled at trace, never '
        'warning', () async {
      final controller = StreamController<List<int>>();
      final call = client.collect(controller.stream);
      await call.cancel();
      controller.close().ignore();
      await check(call).throws<GrpcError>();
      await settle();

      check(records.map((r) => '${r.message}')).deepEquals([
        '⇄ /test.Stream/Collect',
        '⇄ cancelled /test.Stream/Collect',
      ]);
      check(records.last.level).equals(.trace);
    });
  });
}
