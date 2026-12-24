import 'dart:typed_data';

import 'package:checks/checks.dart';
import 'package:stratalog/stratalog.dart';
import 'package:test/test.dart';

void main() {
  group('snapshotData', () {
    test('caller mutation after snapshot is invisible in the copy', () {
      final nested = <String, Object?>{'attempt': 1};
      final data = <String, Object?>{'stats': nested};

      final out = snapshotData(data);
      nested['attempt'] = 2;
      data['stats'] = 'replaced';

      check(out['stats'])
          .isA<Map<Object?, Object?>>()
          .deepEquals({'attempt': 1});
    });

    test('deep-copies nested lists, not just the top-level map', () {
      final items = <Object?>[1, 2, 3];
      final out = snapshotData({'items': items});
      items.add(4);
      check(out['items']).isA<List<Object?>>().deepEquals([1, 2, 3]);
    });

    test('cycle-safe: a self-referencing map renders <cycle>', () {
      final cyclic = <String, Object?>{'note': 'x'};
      cyclic['self'] = cyclic;
      check(snapshotData(cyclic)).deepEquals({'note': 'x', 'self': '<cycle>'});
    });

    test('cycle-safe: a self-referencing list renders <cycle>', () {
      final cyclic = <Object?>[1];
      cyclic.add(cyclic);
      check(snapshotData({'list': cyclic})).deepEquals({
        'list': [1, '<cycle>'],
      });
    });

    test('aliased maps and lists copy at every occurrence, never <cycle>', () {
      final map = <String, Object?>{'id': 7};
      final list = <Object?>[1, 2];
      final data = {
        'wrap': {'a': map, 'b': map, 'c': list, 'd': list},
      };
      check(snapshotData(data)).deepEquals(data);
    });

    test('string-keyed nested map keeps its reified key type', () {
      final out = snapshotData({
        'body': <String, Object?>{'id': 1},
      });

      check(out['body']).isA<Map<String, Object?>>().deepEquals({'id': 1});
    });

    test('TypedData passes through by reference, not copied', () {
      final bytes = Uint8List.fromList([1, 2, 3]);
      final out = snapshotData({'bytes': bytes});
      check(identical(out['bytes'], bytes)).isTrue();
    });

    test('scalars and null pass through untouched', () {
      final out = snapshotData({'n': 1, 's': 'x', 'b': true, 'z': null});
      check(out).deepEquals({'n': 1, 's': 'x', 'b': true, 'z': null});
    });
  });
}
