import 'dart:typed_data';

import 'package:checks/checks.dart';
import 'package:stratalog/redact.dart';
import 'package:test/test.dart';

import 'fixtures.dart';

void main() {
  group('normalizeRedactKey and isRedactedKey', () {
    test('normalizes case, separators, and list-index brackets', () {
      final keys = {normalizeRedactKey('filter[new_password]')};
      check(isRedactedKey('filter[newPassword]', keys)).isTrue();
      check(isRedactedKey('filter[0][new-password]', keys)).isTrue();
      check(isRedactedKey('filter[][NEW_PASSWORD]', keys)).isTrue();
      check(isRedactedKey('outer[filter][2][new_password]', keys)).isTrue();
      check(isRedactedKey('filter[username]', keys)).isFalse();
    });

    test('matches any bracketed segment against plain redact keys', () {
      check(isRedactedKey('auth[access_token]', defaultRedactKeys)).isTrue();
      check(isRedactedKey('users[0][password]', defaultRedactKeys)).isTrue();
      check(isRedactedKey('users[0][handle]', defaultRedactKeys)).isFalse();
    });
  });

  group('redactData', () {
    for (final (kind, wrap) in <(String, Object Function(Object))>[
      ('map', (nested) => {'child': nested}),
      ('list', (nested) => [nested]),
    ]) {
      test('bounds $kind nesting depth instead of overflowing stack', () {
        Object nested = 'leaf';
        for (var i = 0; i < 80; i++) {
          nested = wrap(nested);
        }
        check('${redactData(nested, defaultRedactKeys, maxDepth: 8)}')
          ..contains('<max depth>')
          ..not((it) => it.contains('leaf'));
      });
    }

    test('handles cycles, TypedData, and bracketed paths', () {
      final cycle = <String, Object?>{'ok': 1};
      cycle['self'] = cycle;
      final ids = [1];
      final alias = {'ids': ids};
      final out = redactData(
        {
          'filter': [
            {'ssn': 'secret-ssn', 'name': 'Ada'},
          ],
          'bytes': Uint8List.fromList([1, 2, 3]),
          'cycle': cycle,
          'aliases': [alias, alias],
        },
        {normalizeRedactKey('filter[ssn]')},
      );
      check(out).isA<Map<String, Object?>>().deepEquals({
        'filter': [
          {'ssn': '***', 'name': 'Ada'},
        ],
        'bytes': '<3-byte body>',
        'cycle': {'ok': 1, 'self': '<cycle>'},
        'aliases': [alias, alias],
      });
    });

    test('platform leaves become text, a Uri leaf masks its secrets', () {
      final data = {
        'next': Uri.parse('https://u:p@x.test/cb?access_token=s3cret&ok=1'),
        'wait': const Duration(seconds: 90),
      };
      check(redactData(data, defaultRedactKeys))
          .isA<Map<String, Object?>>()
          .deepEquals({
            'next': 'https://***@x.test/cb?access_token=***&ok=1',
            'wait': '0:01:30.000000',
          });
    });

    test('encodeCustomObject recurses with path, depth and redaction', () {
      Object? encode(Object value, Object? Function(Object?) nested) =>
          value is _Fields ? nested(value.fields) : '$value';
      final data = {
        'wrap': _Fields({'password': 'p', 'ssn': '1', 'ok': 1}),
      };
      final keys = {...defaultRedactKeys, normalizeRedactKey('wrap[ssn]')};

      check(redactData(data, keys, encodeCustomObject: encode))
          .isA<Map<String, Object?>>()
          .deepEquals({
            'wrap': {'password': '***', 'ssn': '***', 'ok': 1},
          });
      check(redactData(data, keys, maxDepth: 2, encodeCustomObject: encode))
          .isA<Map<String, Object?>>()
          .deepEquals({'wrap': '<max depth>'});
    });
  });

  test('redactOrPlaceholder names a producer or encoder throw by type', () {
    Never fail() => throw StateError('s3cret');

    check(redactOrPlaceholder(fail, defaultRedactKeys))
        .equals('<unloggable body: StateError>');
    check(
      redactOrPlaceholder(
        Object.new,
        defaultRedactKeys,
        what: 'query',
        encodeCustomObject: (_, _) => fail(),
      ),
    ).equals('<unloggable query: StateError>');
  });

  group('redactUri and scrubErrorLine', () {
    test('redacts userinfo and indexed query keys', () {
      final uri = Uri.parse(
        'https://user:pass@example.com/search?filter%5B0%5D%5Bssn%5D=123&page=2',
      );
      final safe = redactUri(uri, {normalizeRedactKey('filter[ssn]')});
      check('$safe')
        ..contains('https://***@example.com/search?')
        ..contains('filter%5B0%5D%5Bssn%5D=***')
        ..contains('page=2')
        ..not((it) => it.contains('user:pass'))
        ..not((it) => it.contains('=123'));
      final rel = redactUri(.parse('/login?password=secret#frag'), null);
      check('$rel').equals('/login');
    });

    test('pre-cuts at 4096 without splitting a surrogate pair', () {
      // 😀 spans indices 4095..4096; maxChars lets the pre-cut show through.
      final scrubbed = scrubErrorLine('${'a' * 4095}😀tail', maxChars: 5000);
      check(scrubbed).equals('a' * 4095);
    });

    test('an inline URL scheme matches 32 characters at most', () {
      // Unbounded, a long run without `://` backtracks quadratically. Uri
      // lowercases what matched, which shows where the match began.
      check(redactUrlsInText('${'A' * 40}://u:p@h', const {}))
          .equals('${'A' * 8}${'a' * 32}://***@h');
    });

    test('describeErrorFirstLine strips URL queries and handles throwers', () {
      check(describeErrorFirstLine(ThrowsOnToString()))
          .equals('ThrowsOnToString');
      final err = StateError(
        'failed https://u:p@api.example.com/rpc?message=secret\ndump',
      );
      check(describeErrorFirstLine(err, normalizedRedactKeys: null))
        ..contains('https://***@api.example.com/rpc')
        ..not((it) => it.contains('secret'))
        ..not((it) => it.contains('u:p'))
        ..not((it) => it.contains('dump'));
      check(
        describeErrorFirstLine(
          StateError('line1 tok\nline2'),
          preScrub: (s) => s.replaceAll('tok\nline2', '***'),
        ),
      ).equals('StateError: Bad state: line1 ***');
    });
  });

  group('redactHeaderEntries', () {
    final entries = [
      ('Accept', 'a'),
      ('accept', 'b'),
      ('Cookie', 'c1'),
      ('cookie', 'c2'),
      ('X-Trace', 't'),
    ];
    Map<String, String> redact({required bool mask}) => redactHeaderEntries(
      entries,
      allowlist: {'accept'},
      sensitive: {'cookie'},
      maskSensitiveValues: mask,
    );

    test('masked repeats collapse to one mask; allowlisted ones join', () {
      check(redact(mask: true)).deepEquals({'accept': 'a, b', 'cookie': '***'});
    });

    test('unmasked sensitive repeats join', () {
      check(redact(mask: false))
          .deepEquals({'accept': 'a, b', 'cookie': 'c1, c2'});
    });
  });

  test('header filters match mixed-case names in either set', () {
    const allowlist = {'X-Trace'};
    const sensitive = {'X-Token'};
    const want = {'x-token': '***', 'x-trace': 't'};
    check(
      redactHeaderMap(
        {'x-token': 's', 'x-trace': 't'},
        allowlist: allowlist,
        sensitive: sensitive,
        maskSensitiveValues: true,
      ),
    ).deepEquals(want);
    check(
      redactHeaderEntries(
        [('x-token', 's'), ('x-trace', 't')],
        allowlist: allowlist,
        sensitive: sensitive,
        maskSensitiveValues: true,
      ),
    ).deepEquals(want);
  });

  group('clean and malformed URLs', () {
    test('redactUri returns a clean URL as the identical instance', () {
      final uri = Uri.parse('https://a.example/x?b=2&a=1');
      check(redactUri(uri, defaultRedactKeys)).identicalTo(uri);
    });

    test('redactUri masks an undecodable query whole', () {
      final uri = Uri.parse('https://a.example/x?a=%FF');
      check('${redactUri(uri, defaultRedactKeys)}')
          .equals('https://a.example/x?***');
    });

    test('redactUrlString keeps a clean URL byte-identical', () {
      const url = 'HTTPS://Api.Example.com/x?q=1'; // Uri would lowercase it
      check(redactUrlString(url, defaultRedactKeys)).equals(url);
    });
  });
}

final class _Fields(final Map<String, Object?> fields);
