import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:io' as io show HttpClient;
import 'dart:typed_data';

import 'package:checks/checks.dart';
import 'package:chirp/chirp.dart';
import 'package:connectrpc/connect.dart';
import 'package:connectrpc/io.dart';
import 'package:connectrpc/protobuf.dart';
import 'package:connectrpc/protocol/connect.dart' as connect_protocol;
import 'package:protobuf/protobuf.dart';
import 'package:protobuf/well_known_types/google/protobuf/any.pb.dart';
import 'package:protobuf/well_known_types/google/protobuf/struct.pb.dart';
import 'package:stratalog_connectrpc/stratalog_connectrpc.dart';
import 'package:test/test.dart';

final class _NeverAborts implements AbortSignal {
  const new();

  @override
  DateTime? get deadline => null;

  @override
  Future<ConnectException> get future => .any(const []);
}

/// Hand-rolled proto — no protoc: credential-like fields at the top level, in
/// a nested message, in a repeated message, as map-field keys and in a Struct.
final class _Login extends GeneratedMessage {
  new();

  factory fromJson(Map<String, Object?> json) =>
      _Login()..mergeFromProto3Json(json);

  static final BuilderInfo _info =
      BuilderInfo('test.Login', createEmptyInstance: _Login.new)
        ..aOS(1, 'user')
        ..aOS(2, 'newPassword', protoName: 'new_password')
        ..aOM<_Login>(3, 'card', subBuilder: _Login.new)
        ..pPM<_Login>(4, 'cards', subBuilder: _Login.new)
        ..m<String, String>(
          5,
          'labels',
          keyFieldType: PbFieldType.OS,
          valueFieldType: PbFieldType.OS,
        )
        ..aOM<Struct>(6, 'extra', subBuilder: Struct.new)
        ..aOS(7, 'holder')
        ..aOS(8, 'pin')
        ..pPS(9, 'items')
        ..hasRequiredFields = false;

  @override
  BuilderInfo get info_ => _info;

  @override
  _Login createEmptyInstance() => _Login();

  @override
  _Login clone() => _Login()..mergeFromMessage(this);
}

final class _UnprintableError {
  @override
  String toString() => throw StateError('unprintable');
}

const _bar = '/acme.foo.v1.FooService/Bar';

Spec<String, String> _spec(StreamType type, [String path = _bar]) =>
    Spec(path, type, () => '', () => '');

const _bigSpec = Spec<_Login, _Login>(
  '/acme.foo.v1.FooService/Big',
  .unary,
  _Login.new,
  _Login.new,
);

UnaryRequest<I, O> _unary<I extends Object, O extends Object>(
  Spec<I, O> spec,
  I message, {
  Headers? headers,
}) => UnaryRequest(
  spec,
  'https://api.example.com${spec.procedure}',
  headers ?? Headers(),
  message,
  const _NeverAborts(),
);

UnaryRequest<String, String> _request({Headers? headers}) =>
    _unary(_spec(.unary), 'ping', headers: headers);

StreamRequest<String, String> _streamRequest([String path = _bar]) =>
    StreamRequest(
      _spec(.bidi, path),
      'https://api.example.com$path',
      Headers(),
      const .empty(),
      const _NeverAborts(),
    );

AnyFn<I, O> _replies<I extends Object, O extends Object>(O message) =>
    (request) async =>
        UnaryResponse(request.spec, Headers(), message, Headers());

AnyFn<String, String> _streams(
  Stream<String> messages, {
  Headers? headers,
  Headers? trailers,
}) =>
    (request) async => StreamResponse(
      request.spec,
      headers ?? Headers(),
      messages,
      trailers ?? Headers(),
    );

void main() {
  late List<LogRecord> records;

  setUp(() {
    records = [];
    Chirp.root = ChirpLogger().addWriter(DelegatedChirpWriter(records.add));
    addTearDown(() => Chirp.root = null);
  });

  /// Runs one call failing with [thrown] — unary, or a stream erroring on its
  /// first event (after one message when [messageFirst]) — checks the caller
  /// gets [thrown] itself and the last record carries its stack trace, and
  /// returns that record.
  Future<LogRecord> failingCall(
    Object thrown, {
    Interceptor? tap,
    bool stream = false,
    bool messageFirst = false,
    String path = _bar,
  }) async {
    final trace = StackTrace.current;
    final wrapped = (tap ?? loggerConnectInterceptor())<String, String>(
      (request) => stream
          ? .value(
              StreamResponse(
                request.spec,
                Headers(),
                .fromFutures([
                  if (messageFirst) .value('a'),
                  .error(thrown, trace),
                ]),
                Headers(),
              ),
            )
          : .error(thrown, trace),
    );
    if (stream) {
      final response =
          await wrapped(_streamRequest(path)) as StreamResponse<String, String>;
      await check(response.message.toList())
          .throws<Object>((it) => it.identicalTo(thrown));
    } else {
      await check(wrapped(_unary(_spec(.unary, path), 'ping')))
          .throws<Object>((it) => it.identicalTo(thrown));
    }
    check(records.last.stackTrace).identicalTo(trace);
    return records.last;
  }

  test('success logs procedure with duration at trace', () async {
    final interceptor = loggerConnectInterceptor();
    final wrapped = interceptor<String, String>(_replies('pong'));

    final response = await wrapped(_request());

    check(response).isA<UnaryResponse<String, String>>();
    check(records.map((r) => '${r.message}')).deepEquals([
      '→ /acme.foo.v1.FooService/Bar',
      '← OK /acme.foo.v1.FooService/Bar',
    ]);
    check(records.map((r) => r.level)).every((it) => it.equals(.trace));
    check(records.last.data['duration_ms']).isA<int>();
  });

  test('large message lands in record data verbatim when logBodies is true — '
      'no clipping', () async {
    // Fresh copy per use: a producer clipping the sent instance in place must
    // not clip the expectation too.
    Map<String, Object?> body() => {
      'user': 'a' * 5000,
      'items': [for (var i = 0; i < 150; i++) 'item_$i'],
    };
    final message = _Login.fromJson(body());

    final wrapped = loggerConnectInterceptor(logBodies: true)<_Login, _Login>(
      _replies(message),
    );
    await wrapped(_unary(_bigSpec, message));

    check(records.first.data['request_body']! as Map<String, Object?>)
        .deepEquals(body());
    check(records.last.data['response_body']! as Map<String, Object?>)
        .deepEquals(body());
  });

  for (final (name, tap, headers, want)
      in <(String, Interceptor, Headers, Map<String, Object?>)>[
        (
          'sensitive headers masked by default, unlisted dropped, allowlisted '
              'kept',
          loggerConnectInterceptor(),
          Headers()
            ..add('authorization', 'Bearer secret-token')
            ..add('x-request-id', 'r1')
            ..add('x-internal-envelope', 'noise'),
          {'authorization': '***', 'x-request-id': 'r1'},
        ),
        (
          'custom sensitiveHeaders and headerAllowlist match regardless of '
              'caller casing and combine multi-value headers',
          loggerConnectInterceptor(
            sensitiveHeaders: {'X-Firebase-AppCheck'},
            headerAllowlist: {'X-Trace-Id'},
          ),
          Headers()
            ..add('x-firebase-appcheck', 'secret-appcheck')
            ..add('x-trace-id', 't1')
            ..add('x-trace-id', 't2'),
          {'x-firebase-appcheck': '***', 'x-trace-id': 't1, t2'},
        ),
        (
          'sensitive headers verbatim when opted out',
          loggerConnectInterceptor(maskSensitiveValues: false),
          Headers()..add('authorization', 'Bearer secret-token'),
          {'authorization': 'Bearer secret-token'},
        ),
      ]) {
    test(name, () async {
      await tap<String, String>(_replies('pong'))(_request(headers: headers));

      // Whole data: no other key can carry a header value.
      check(records.first.data).deepEquals({'headers': want});
    });
  }

  for (final (name, stream, thrown, code, errorCode)
      in <(String, bool, Object, String, String?)>[
        (
          'ConnectException logs code, error-code trailer, rethrows',
          false,
          ConnectException(
            .notFound,
            'missing',
            metadata: Headers()..add('error-code', 'geo.404'),
          ),
          'not_found',
          'geo.404',
        ),
        (
          'non-Connect unary error logs a failure line and propagates',
          false,
          StateError('boom'),
          '-',
          null,
        ),
        (
          'stream ConnectException logs failure exactly once with code and '
              'error-code trailer, rethrows',
          true,
          ConnectException(
            .unavailable,
            'dropped',
            metadata: Headers()..add('error-code', 'net.503'),
          ),
          'unavailable',
          'net.503',
        ),
        (
          'non-Connect stream error logs a terminal failure line and '
              'propagates',
          true,
          StateError('boom'),
          '-',
          null,
        ),
      ]) {
    test(name, () async {
      final record = await failingCall(
        thrown,
        stream: stream,
        messageFirst: stream,
      );

      check(records.map((r) => '${r.message}'))
          .deepEquals(['${stream ? '⇄' : '→'} $_bar', '✗ $code $_bar']);
      check(record.level).equals(.warning);
      check(record.error).not((it) => it.identicalTo(thrown));
      check(record.data['error_code']).equals(errorCode);
      check(record.data.containsKey('error_code')).equals(errorCode != null);
      check(record.data['duration_ms']).isA<int>();
    });
  }

  test('a custom errorCodeTrailer is read, the default key ignored', () async {
    final record = await failingCall(
      ConnectException(
        .notFound,
        'missing',
        metadata: Headers()
          ..add('error-code', 'geo.404')
          ..add('x-app-code', 'app.1'),
      ),
      tap: loggerConnectInterceptor(errorCodeTrailer: 'x-app-code'),
    );

    check(record.data['error_code']).equals('app.1');
  });

  test('logBodies defaults to false and pins the release shape — no body keys '
      'ever', () async {
    final message = _Login.fromJson({'user': 'user-payload'});
    final wrapped = loggerConnectInterceptor()<_Login, _Login>(
      _replies(message),
    );
    await wrapped(_unary(_bigSpec, message));

    check(records.map((r) => '${r.message}')).deepEquals([
      '→ /acme.foo.v1.FooService/Big',
      '← OK /acme.foo.v1.FooService/Big',
    ]);
    // The release contract: only procedure, code, error-code trailer,
    // duration, and headers — a future tap change reintroducing body dumps
    // must fail here.
    final keys = records.expand((r) => r.data.keys).toSet();
    check(keys.difference({'headers', 'duration_ms', 'error_code'})).isEmpty();
    check(records.map((r) => '${r.message} ${r.data}').join('\n'))
        .not((it) => it.contains('user-payload'));
  });

  test('protoLogShape under name stripping is the tag-keyed map', () {
    final message = _Login.fromJson({
      'user': 'hi',
      'items': ['a', 'b'],
    });

    check(protoLogShape(message, namesStripped: true))
        .isA<Map<String, Object?>>()
        .deepEquals({
          '1': 'hi',
          '9': ['a', 'b'],
        });
  });

  test('clean stream logs done exactly once, headers and trailers '
      'pass by reference', () async {
    final headers = Headers()..add('x-init', 'h1');
    final trailers = Headers()..add('x-trailer', 't1');
    final wrapped = loggerConnectInterceptor()<String, String>(
      _streams(.fromIterable(['a', 'b']), headers: headers, trailers: trailers),
    );
    final response =
        await wrapped(_streamRequest()) as StreamResponse<String, String>;

    // The request line is logged at headers, before anyone listens.
    check(records.length).equals(1);
    check(identical(response.headers, headers)).isTrue();
    check(identical(response.trailers, trailers)).isTrue();
    check(await response.message.toList()).deepEquals(['a', 'b']);
    check(records.map((r) => '${r.message}')).deepEquals([
      '⇄ /acme.foo.v1.FooService/Bar',
      '⇄ done /acme.foo.v1.FooService/Bar',
    ]);
    check(records.last.level).equals(.trace);
    check(records.last.data['duration_ms']).isA<int>();
  });

  for (final (after, send, want)
      in <(String, void Function(StreamController<String>), List<String>)>[
        ('nothing', (_) {}, ['⇄ $_bar']),
        ('another message', (c) => c.add('b'), ['⇄ $_bar']),
        ('a server close', (c) => c.close(), ['⇄ $_bar', '⇄ done $_bar']),
        (
          'a server error',
          (c) => c.addError(StateError('boom')),
          ['⇄ $_bar', '✗ - $_bar'],
        ),
      ]) {
    test('stream subscription cancel, then $after, logs ${want.length} '
        'line(s)', () async {
      final source = StreamController<String>();
      addTearDown(source.close);
      final wrapped = loggerConnectInterceptor()<String, String>(
        _streams(source.stream),
      );
      final response =
          await wrapped(_streamRequest()) as StreamResponse<String, String>;
      final subscription = response.message.listen((_) {});
      source.add('a');
      await pumpEventQueue();

      // Never completes until the next server event; a post-cancel server
      // error rejects it (the tap rethrows), so it is not awaited.
      subscription.cancel().ignore();
      send(source);
      await pumpEventQueue();

      check(records.map((r) => '${r.message}')).deepEquals(want);
    });
  }

  test('stream calls log no bodies even with logBodies on', () async {
    final wrapped = loggerConnectInterceptor(logBodies: true)<String, String>(
      _streams(.fromIterable(['a'])),
    );
    final response =
        await wrapped(_streamRequest()) as StreamResponse<String, String>;
    await response.message.drain<void>();

    check(records.map((r) => '${r.message}'))
        .deepEquals(['⇄ $_bar', '⇄ done $_bar']);
    final keys = records.expand((r) => r.data.keys).toSet();
    check(keys.difference({'headers', 'duration_ms'})).isEmpty();
  });

  group('failure record error withholds what the record withholds', () {
    String recordText(LogRecord record) =>
        '${record.message} ${record.data} ${record.error}';

    for (final (name, thrown, want) in <(String, Object, String)>[
      (
        'ConnectException wrapping a body',
        ConnectException.from(
          const FormatException('Bad JSON', '{"token": "secret-body"}', 1),
          .internal,
        ),
        '[internal] FormatException',
      ),
      (
        'ConnectException metadata, details and cause',
        ConnectException(
          .permissionDenied,
          'denied',
          cause: 'secret-cause',
          metadata: Headers()..add('set-cookie', 'secret-cookie'),
          details: [ErrorDetail('t', Uint8List(0), 'secret-detail')],
        ),
        '[permission_denied] denied',
      ),
      (
        'non-Connect error carrying a GET URL',
        HttpException(
          'Connection closed',
          uri: .parse('https://api.example.com/a.B/C?message=secret-body'),
        ),
        'HttpException: Connection closed, uri = https://api.example.com/a.B/C',
      ),
      (
        'ConnectException message carrying a GET URL',
        ConnectException(
          .unknown,
          'upstream https://api.example.com/a.B/C?message=secret-body',
        ),
        '[unknown] upstream https://api.example.com/a.B/C',
      ),
      (
        'multi-line ConnectException message',
        ConnectException(.unknown, 'first\nsecret-second-line'),
        '[unknown] first',
      ),
      (
        'multi-line non-Connect error',
        const HttpException('Connection closed\nsecret-second-line'),
        'HttpException: Connection closed',
      ),
      (
        'raw FormatException carrying a body',
        const FormatException('Bad JSON', '{"token": "secret-body"}', 1),
        'FormatException',
      ),
      (
        'ArgumentError echoing a header value',
        ArgumentError.value(
          'Bearer sécret-token',
          'value',
          'Contains invalid characters.',
        ),
        'ArgumentError',
      ),
    ]) {
      test('unary: $name', () async {
        final record = await failingCall(thrown);
        check(recordText(record)).not((it) => it.contains('secret'));
        check('${record.error}').equals(want);
        check(record.error).not((it) => it.identicalTo(thrown));
        if (thrown is ConnectException) {
          check(record.error).isA<ConnectException>()
            ..has((e) => e.code, 'code').equals(thrown.code)
            ..has((e) => e.metadata.entries, 'metadata').isEmpty()
            ..has((e) => e.details, 'details').isEmpty()
            ..has((e) => e.cause, 'cause').isNull();
        }
      });
    }

    for (final (name, body) in [
      ('malformed JSON', '{"user": secret-body}'),
      ('map key in a decode path', '{"labels": {"secret-key": 5}}'),
    ]) {
      test('real transport: $name', () async {
        Future<HttpResponse> client(HttpRequest _) async => HttpResponse(
          200,
          Headers()..add('content-type', 'application/json'),
          .value(utf8.encode(body)),
          Headers(),
        );
        final transport = connect_protocol.Transport(
          baseUrl: 'https://api.example.com',
          codec: const JsonCodec(),
          httpClient: client,
          interceptors: [loggerConnectInterceptor()],
        );

        await check(transport.unary(_bigSpec, _Login()))
            .throws<ConnectException>();
        final record = records.last;
        check(recordText(record)).not((it) => it.contains('secret'));
        check('${record.error}').equals('[internal] FormatException');
      });
    }

    test('real io client: a rejected header value', () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      addTearDown(() => server.close(force: true));
      server.listen((request) => request.response.close());
      final client = io.HttpClient();
      addTearDown(() => client.close(force: true));
      final transport = connect_protocol.Transport(
        baseUrl: 'http://${server.address.host}:${server.port}',
        codec: const JsonCodec(),
        httpClient: createHttpClient(client),
        interceptors: [loggerConnectInterceptor()],
      );

      await check(
        transport.unary(
          _bigSpec,
          _Login(),
          CallOptions(
            headers: Headers()..add('authorization', 'Bearer secret-token\n'),
          ),
        ),
      ).throws<FormatException>(
        (it) => it.has((e) => '$e', 'text').contains('secret-token'),
      );
      final record = records.last;
      check(recordText(record)).not((it) => it.contains('secret-token'));
      check('${record.error}').equals('FormatException');
    });

    for (final (name, message) in [
      ('dotted', 'a.' * 16000),
      ('scheme separators', '://' * 10000),
    ]) {
      test('bounds the work on a long $name message', () async {
        final record = await failingCall(
          ConnectException(.unknown, 'https://h.co/?k=v $message'),
        );

        // Redaction drops the 4-char query after the cut to 4096; cutting last
        // would leave 4 more, not cutting at all thousands.
        check('${record.error}').endsWith('…(+${4096 - 4 - 256} chars)');
        check('${record.error}'.length).isLessThan(300);
      });
    }

    test('an error whose toString throws logs its type', () async {
      final record = await failingCall(_UnprintableError());
      check(record.error).equals('_UnprintableError');
    });

    test('logBodies still sanitises errors and metadata', () async {
      final thrown = ConnectException(
        .internal,
        'FormatException: Bad JSON\n{"password": "secret-body"}',
        cause: const FormatException('Bad JSON', '{"password": "secret-body"}'),
        metadata: Headers()..add('set-cookie', 'sid=secret-cookie'),
      );
      final record = await failingCall(
        thrown,
        tap: loggerConnectInterceptor(logBodies: true),
      );

      check(record.error)
          .isA<ConnectException>()
          .has((e) => e.metadata.entries.isEmpty, 'metadata empty')
          .isTrue();
      check(recordText(record))
        ..not((it) => it.contains('secret-body'))
        ..not((it) => it.contains('secret-cookie'));
    });
  });

  group('logBodies masks body keys and redacted procedures', () {
    const procedure = '/acme.auth.v1.AuthService/Login';
    const redactedBody = '*** redacted body ***';

    Map<String, Object?> verbatim() => {
      'user': 'ada',
      'newPassword': 'secret-pw',
      'card': {'holder': 'Ada', 'pin': 'secret-pin'},
      'cards': [
        {'holder': 'Bob', 'pin': 'secret-pin-2'},
      ],
      'labels': {'apiKey': 'secret-key', 'new.password': 'kept'},
      'extra': {'client_secret': 'secret-cs', 'plan': 'pro'},
    };

    _Login login() => .fromJson(verbatim());

    Map<String, Object?> masked() => {
      'user': 'ada',
      'newPassword': '***',
      'card': {'holder': 'Ada', 'pin': '***'},
      'cards': [
        {'holder': 'Bob', 'pin': '***'},
      ],
      'labels': {'apiKey': '***', 'new.password': 'kept'},
      'extra': {'client_secret': '***', 'plan': 'pro'},
    };

    Future<List<LogRecord>> exchange(
      Interceptor interceptor, {
      String path = procedure,
    }) async {
      final spec = Spec<_Login, _Login>(path, .unary, _Login.new, _Login.new);
      final wrapped = interceptor<_Login, _Login>(_replies(login()));
      await wrapped(_unary(spec, login()));
      return records;
    }

    Condition<Object?> isBody(Map<String, Object?> body) =>
        (it) => it.isA<Map<String, Object?>>().deepEquals(body);
    final authService = loggerConnectInterceptor(
      logBodies: true,
      redactBodyPaths: {'AuthService/'},
    );

    for (final (name, interceptor, path, want)
        in <(String, Interceptor, String, Condition<Object?>)>[
          (
            'default keys at depth, in lists, as map keys and in a Struct',
            loggerConnectInterceptor(logBodies: true),
            procedure,
            isBody(masked()),
          ),
          (
            'header unmasking leaves body keys masked',
            loggerConnectInterceptor(
              logBodies: true,
              maskSensitiveValues: false,
            ),
            procedure,
            isBody(masked()),
          ),
          (
            'an empty redactKeys logs verbatim',
            loggerConnectInterceptor(logBodies: true, redactKeys: const {}),
            procedure,
            isBody(verbatim()),
          ),
          (
            'redactKeys entry NEW-PASSWORD matches normalized body keys',
            loggerConnectInterceptor(
              logBodies: true,
              redactKeys: {'NEW-PASSWORD'},
            ),
            procedure,
            isBody({...verbatim(), 'newPassword': '***'}),
          ),
          (
            'a redactBodyPaths service prefix replaces both bodies',
            authService,
            procedure,
            (it) => it.equals(redactedBody),
          ),
          (
            'a matched key masks message, list and map values whole',
            loggerConnectInterceptor(
              logBodies: true,
              redactKeys: {'card', 'cards', 'labels', 'extra'},
            ),
            procedure,
            isBody({
              'user': 'ada',
              'newPassword': 'secret-pw',
              'card': '***',
              'cards': '***',
              'labels': '***',
              'extra': '***',
            }),
          ),
          (
            'redactBodyPaths leaves an unmatched method key-masked',
            authService,
            '/acme.foo.v1.FooService/Login',
            isBody(masked()),
          ),
        ]) {
      test(name, () async {
        final records = await exchange(interceptor, path: path);

        check(records.first.data['request_body']).which(want);
        check(records.last.data['response_body']).which(want);
      });
    }

    final card = _Login.fromJson({'holder': 'Ada'});
    final unregisteredAny = Any.pack(_Login.fromJson({'pin': 'secret-any'}));
    final readable = isBody({'holder': 'Ada'});
    Condition<Object?> isPlaceholder(String type) =>
        (it) => it.equals('<unloggable body: $type>');

    for (final (name, sent, received, wantRequest, wantResponse)
        in <(String, Object, Object, Condition<Object?>, Condition<Object?>)>[
          (
            'request is an unregistered Any',
            unregisteredAny,
            card,
            isPlaceholder('ArgumentError'),
            readable,
          ),
          (
            'response is an unregistered Any',
            card,
            unregisteredAny,
            readable,
            isPlaceholder('ArgumentError'),
          ),
          (
            'request toString throws',
            _UnprintableError(),
            card,
            isPlaceholder('StateError'),
            readable,
          ),
        ]) {
      test('unloggable body logs a placeholder: $name', () async {
        final spec = Spec<Object, Object>(
          procedure,
          .unary,
          () => sent,
          () => received,
        );
        var calls = 0;
        final response = UnaryResponse(spec, Headers(), received, Headers());
        Future<Response<Object, Object>> reply(Request<Object, Object> _) {
          calls++;
          return .value(response);
        }

        final got = await loggerConnectInterceptor(
          logBodies: true,
        )<Object, Object>(reply)(_unary(spec, sent));

        check(got).identicalTo(response);
        check(calls).equals(1);
        check(records.map((r) => '${r.message}'))
            .deepEquals(['→ $procedure', '← OK $procedure']);
        check(records.first.data['request_body']).which(wantRequest);
        check(records.last.data['response_body']).which(wantResponse);
      });
    }

    test('logBodies off ignores redactBodyPaths and logs no body', () async {
      final records = await exchange(
        loggerConnectInterceptor(redactBodyPaths: {procedure}),
      );

      final keys = records.expand((r) => r.data.keys).toSet();
      check(keys.difference({'headers', 'duration_ms'})).isEmpty();
    });

    for (final (label, stream, logBodies, path) in [
      ('unary failure: a matched procedure', false, true, procedure),
      ('stream failure: a matched procedure', true, true, procedure),
      ('stream failure: an unmatched procedure', true, true, _bar),
      ('unary failure: matched with logBodies off', false, false, procedure),
      ('stream failure: matched with logBodies off', true, false, procedure),
    ]) {
      test('$label is sanitised too', () async {
        final record = await failingCall(
          ConnectException.from(
            const FormatException('Bad JSON', '{"password": "secret-body"}'),
            .internal,
          ),
          tap: loggerConnectInterceptor(
            logBodies: logBodies,
            redactBodyPaths: {procedure},
          ),
          stream: stream,
          path: path,
        );
        check('${record.error}').equals('[internal] FormatException');
      });
    }
  });
}
