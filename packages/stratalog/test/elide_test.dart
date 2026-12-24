import 'dart:typed_data';

import 'package:checks/checks.dart';
import 'package:chirp/chirp.dart';
import 'package:stratalog/stratalog.dart';
import 'package:test/test.dart';

import 'fixtures.dart';

/// Captures the record its wrapper hands down — proves what [ElidingFormatter]
/// forwards without rendering. Non-default separator/caller flag prove
/// delegation.
final class _CaptureFormatter extends ChirpFormatter {
  LogRecord? seen;

  @override
  bool get requiresCallerInfo => true;

  @override
  String get recordSeparator => '\x1E\n';

  @override
  void format(LogRecord record, MessageBuffer buffer) => seen = record;
}

void main() {
  group('clipString', () {
    test('keeps strings within the cap', () {
      check(clipString('short', 32)).equals('short');
    });

    test('appends the dropped-count suffix past the cap', () {
      check(clipString('x' * 40, 8)).equals('${'x' * 8}…(+32 chars)');
    });

    test('backs off a split surrogate pair rather than emit a lone half', () {
      // '😀' is a surrogate pair (2 code units). Cutting at 5 would split the
      // pair, so the cut backs off to 4 and reports 2 dropped code units.
      check(clipString('abcd😀', 5)).equals('abcd…(+2 chars)');
    });

    test('returns verbatim when the cap is non-positive', () {
      check(clipString('anything', 0)).equals('anything');
    });
  });

  group('elideData values', () {
    test('elides a base64/binary blob to a size summary', () {
      check(elideData({'avatar': 'A' * 600})['avatar'])
          .equals('<600-char blob elided>');
    });

    test('elides a data URI', () {
      final uri = 'data:image/png;base64,${'Z' * 80}';
      check(elideData({'img': uri})['img'])
          .equals('<${uri.length}-char blob elided>');
    });

    test('long prose clips instead of blob-eliding', () {
      final prose = 'hello world ' * 60; // 720 chars, past the blob floor
      check(elideData({'note': prose}, const .new(maxStringChars: 8))['note'])
          .equals('hello wo…(+712 chars)');
    });

    test('a data URI of 64 chars or fewer is kept', () {
      final uri = 'data:${'Z' * 59}';
      check(elideData({'img': uri})['img']).equals(uri);
    });

    test('summarizes TypedData instead of boxing bytes as an Iterable', () {
      final bytes = Uint8List.fromList(.filled(64, 7));
      check(elideData({'raw': bytes})['raw']).equals('<64-byte blob elided>');
    });

    test('list elements elide with the same budget and keepKeys', () {
      final out = elideData({
        'items': [
          'x' * 100,
          {'id': 'A' * 2000},
          [1, 2, 3, 4],
        ],
      }, const .new(maxStringChars: 8, maxArrayItems: 3));
      check(out['items']).isA<List<Object?>>().deepEquals([
        '${'x' * 8}…(+92 chars)',
        {'id': 'A' * 2000},
        [1, 2, 3, '…(+1 more)'],
      ]);
    });

    test('passes numbers, bools and null through untouched', () {
      final data = {'n': 42, 'b': true, 'z': null};
      check(elideData(data)).deepEquals(data);
    });

    test('a self-referencing map renders <cycle> instead of overflowing', () {
      final cyclic = <Object?, Object?>{'note': 'x'};
      cyclic['self'] = cyclic;
      check(elideData({'root': cyclic})).deepEquals({
        'root': {'note': 'x', 'self': '<cycle>'},
      });
    });

    test('a self-referencing list renders <cycle> instead of overflowing', () {
      final cyclic = <Object?>[1, 2];
      cyclic.add(cyclic);
      check(elideData({'root': cyclic})).deepEquals({
        'root': [1, 2, '<cycle>'],
      });
    });
  });

  group('elideData', () {
    test('returns a typed map with top-level keepKeys intact', () {
      final out = elideData({
        'id': 'A' * 2000,
        'note': 'x' * 100,
      }, const .new(maxStringChars: 8));
      check(out['id']).equals('A' * 2000);
      check(out['note']).equals('${'x' * 8}…(+92 chars)');
    });

    test('nested values elide with the same budget and keepKeys', () {
      final out = elideData({
        'body': {'id': 'A' * 2000, 'note': 'x' * 100},
      }, const .new(maxStringChars: 8));
      check(out['body'])
          .isA<Map<Object?, Object?>>()
          .deepEquals({'id': 'A' * 2000, 'note': '${'x' * 8}…(+92 chars)'});
    });

    test('aliased maps and lists elide at every occurrence, never <cycle>', () {
      final list = ['x' * 100];
      final map = {'note': list};
      final elided = {
        'note': ['${'x' * 8}…(+92 chars)'],
      };
      check(
        elideData({'first': map, 'second': map}, const .new(maxStringChars: 8)),
      ).deepEquals({'first': elided, 'second': elided});
    });

    test('returns the same map under ElisionConfig.none', () {
      final data = {'note': 'x' * 5000, 'items': List.filled(40, 0)};
      check(elideData(data, .none)).identicalTo(data);
    });
  });

  group('ElidingFormatter', () {
    test('passes an empty-data record through untouched', () {
      final inner = _CaptureFormatter();
      final rec = record(data: {});
      ElidingFormatter.of(inner, const .new()).format(rec, .file());
      check(inner.seen).identicalTo(rec);
    });

    test('delegates recordSeparator and requiresCallerInfo to inner', () {
      final formatter = ElidingFormatter.of(_CaptureFormatter(), const .new());
      check(formatter.recordSeparator).equals('\x1E\n');
      check(formatter.requiresCallerInfo).isTrue();
    });

    test('renders a dio-style body as readable elided JSON, not a flat '
        'escaped string', () {
      // The end-to-end deliverable through the real console formatter: the
      // blob is summarised, the vital field survives, and it stays indented
      // JSON — the exact failure mode of the old tail-chop.
      final buffer = ConsoleMessageBuffer(
        capabilities: const TerminalCapabilities(),
      );
      ElidingFormatter.of(
        StructuredLogFormatter(showTimestamp: false, showLocation: false),
        const .new(),
      ).format(
        record(
          data: {
            'body': {'avatar': 'A' * 4000, 'error': 'account suspended'},
          },
        ),
        MessageBuffer(buffer),
      );
      final output = buffer.toString();
      check(output).contains('<4000-char blob elided>');
      check(output).contains('"error": "account suspended"');
    });

    test('preserves caller and loggerName through the eliding copy', () {
      // copyWith(data:) must not drop the fields the header renders from,
      // else wrapping silently kills the file:line • method location.
      final inner = _CaptureFormatter();
      final caller = StackTrace.current;
      ElidingFormatter.of(inner, const .new()).format(
        record(
          caller: caller,
          loggerName: 'Network',
          data: {'body': 'x' * 100},
        ),
        .file(),
      );
      check(inner.seen!.caller).identicalTo(caller);
      check(inner.seen!.loggerName).equals('Network');
    });
  });

  group('layerElision', () {
    LogRecord layerRecord(String layer, Map<String, Object?> data) =>
        record(loggerName: layer, data: data);

    test('a layer configured with ElisionConfig.none passes to inner '
        'verbatim — the identical instance, no copy', () {
      final inner = _CaptureFormatter();
      final record = layerRecord('Network', {'body': 'x' * 5000});
      ElidingFormatter.of(
        inner,
        const .new(),
        layerElision: const {'Network': .none},
      ).format(record, .file());
      check(inner.seen).identicalTo(record);
    });

    for (final layer in ['Network', 'Storage', 'Payments']) {
      test('$layer uses the instance budget under defaultLayerElision', () {
        final inner = _CaptureFormatter();
        ElidingFormatter.of(
          inner,
          const .new(maxStringChars: 8),
          layerElision: defaultLayerElision,
        ).format(layerRecord(layer, {'note': 'x' * 100}), .file());
        check(inner.seen!.data['note']).equals('${'x' * 8}…(+92 chars)');
      });
    }

    test('a State record clips at the vital budget, keepKeys verbatim', () {
      final inner = _CaptureFormatter();
      final id = 'A' * 600; // long + base64-ish → would normally blob-elide
      ElidingFormatter.of(
        inner,
        const .new(),
        layerElision: defaultLayerElision,
      ).format(
        layerRecord('State', {
          'id': id,
          'note': 'x' * 500,
          'tags': List.filled(20, 0),
        }),
        .file(),
      );
      check(inner.seen!.data['id']).equals(id);
      check(inner.seen!.data['note']).equals('${'x' * 200}…(+300 chars)');
      check(inner.seen!.data['tags'])
          .isA<List<Object?>>()
          .deepEquals([...List.filled(8, 0), '…(+12 more)']);
      check(ElisionConfig.vital.keepKeys).deepEquals(defaultKeepKeys);
    });

    test('of(none) disables the instance budget — unlisted layers pass '
        'verbatim while a per-layer enabled config still elides', () {
      final inner = _CaptureFormatter();
      final formatter = ElidingFormatter.of(
        inner,
        .none,
        layerElision: const {'State': .vital},
      );

      final untouched = layerRecord('App', {'body': 'x' * 5000});
      formatter.format(untouched, .file());
      check(inner.seen).identicalTo(untouched);

      formatter.format(layerRecord('State', {'note': 'x' * 500}), .file());
      check(inner.seen!.data['note']).equals('${'x' * 200}…(+300 chars)');
    });

    test('a per-layer enabled config overrides the instance budget', () {
      final inner = _CaptureFormatter();
      ElidingFormatter.of(
        inner,
        const .new(maxStringChars: 8),
        layerElision: const {
          'Auth': .new(maxStringChars: 16, keepKeys: {'kept'}),
        },
      ).format(
        layerRecord('Auth', {'note': 'x' * 100, 'kept': 'y' * 100}),
        .file(),
      );
      check(inner.seen!.data)
          .deepEquals({'note': '${'x' * 16}…(+84 chars)', 'kept': 'y' * 100});
    });
  });
}
