import 'package:checks/checks.dart';
import 'package:chirp/chirp.dart';
import 'package:stratalog/stratalog.dart';
import 'package:test/test.dart';

import '../tool/contrast_report.dart' show contrast, luminance;

/// The palette's core promise, enforced: every color stays readable on the
/// four target backgrounds. Sweep replacements with
/// `dart run tool/contrast_report.dart` before changing a pick.
const _backgrounds = <String, (int, int, int)>{
  'solarized light #fdf6e3': (0xfd, 0xf6, 0xe3),
  'soft gray light #f2f0eb': (0xf2, 0xf0, 0xeb),
  'solarized dark #002b36': (0x00, 0x2b, 0x36),
  'soft gray dark #1e1e1e': (0x1e, 0x1e, 0x1e),
};

const _minRatio = 3.0;

void main() {
  final foregrounds = <String, ConsoleColor>{
    ...LogPalette.domains,
    'level:critical': LogPalette.critical,
    'level:error': LogPalette.error,
    'level:warning': LogPalette.warning,
    'level:success': LogPalette.success,
    'errorBody': LogPalette.errorBody,
    for (final (i, c) in LogPalette.hashPool.indexed) 'hashPool[$i]': c,
  };

  for (final MapEntry(key: bgName, value: (r, g, b)) in _backgrounds.entries) {
    test('palette passes >= $_minRatio contrast on $bgName', () {
      final bgLum = luminance(r, g, b);
      final failures = <String>[
        for (final MapEntry(key: name, value: color) in foregrounds.entries)
          if (contrast(luminance(color.r, color.g, color.b), bgLum)
              case final ratio when ratio < _minRatio)
            '$name -> ${ratio.toStringAsFixed(2)}',
      ];
      check(because: failures.join('\n'), failures).isEmpty();
    });
  }

  group('badges', () {
    const minBadgeRatio = 7.0; // WCAG AAA
    final textLum = luminance(
      LogPalette.badgeText.r,
      LogPalette.badgeText.g,
      LogPalette.badgeText.b,
    );
    double onBadge(ConsoleColor bg) =>
        contrast(luminance(bg.r, bg.g, bg.b), textLum);

    test('pre-defined badges pass >= $minBadgeRatio under badgeText', () {
      final failures = [
        for (final MapEntry(key: name, value: bg) in LogPalette.badges.entries)
          if (onBadge(bg) < minBadgeRatio)
            '$name ${LogPalette.hex(bg)} -> ${onBadge(bg).toStringAsFixed(2)}',
      ];
      check(because: failures.join('\n'), failures).isEmpty();
    });

    test('any accent lifts to a badge passing >= $minBadgeRatio', () {
      final accents = <ConsoleColor>[
        for (var i = 0; i < 256; i++) IndexedColor(i),
        for (var v = 0; v < 0x1000000; v += 0x010307) RgbColor.hex(v),
      ];
      final failures = [
        for (final accent in accents)
          if (LogPalette.badgeFor('Custom', accent) case final bg
              when onBadge(bg) < minBadgeRatio)
            '$accent -> ${LogPalette.hex(bg)}',
      ];
      check(because: failures.take(10).join('\n'), failures).isEmpty();
    });

    test('pre-defined layers keep their badge until recolored', () {
      for (final MapEntry(key: name, value: accent)
          in LogPalette.domains.entries) {
        check<ConsoleColor?>(LogPalette.badgeFor(name, accent))
            .equals(LogPalette.badges[name]);
      }
      check<ConsoleColor?>(LogPalette.badgeFor(null, LogPalette.app))
          .equals(LogPalette.badges['App']);
      check(LogPalette.badgeFor('Network', Ansi256.green4_28))
          .equals(const IndexedColor(151)); // #008700 lifted, not the default
    });

    // Shared with strata's ui/theme_test.go: both lift the same colors to
    // the same pastels.
    test('lift matches strata pastel', () {
      check({
        for (final hex in [
          0x0087ff,
          0x000000,
          0x808080,
          0xd700ff,
          0x008700,
          0x878700,
          0xffffff,
        ])
          LogPalette.hex(RgbColor.hex(hex)): LogPalette.hex(
            LogPalette.badgeFor('Custom', RgbColor.hex(hex)),
          ),
      }).deepEquals({
        '#0087ff': '#afd7ff',
        '#000000': '#afafaf',
        '#808080': '#d7d7d7',
        '#d700ff': '#ffafff',
        '#008700': '#afd7af',
        '#878700': '#d7d7af',
        '#ffffff': '#ffffff',
      });
    });
  });

  test('severity band hues are exclusive to severity colors', () {
    // Red/orange/hot-pink must always mean "how bad", never "which layer".
    final severity = {
      LogPalette.critical,
      LogPalette.error,
      LogPalette.warning,
      LogPalette.errorBody,
    };
    check(
      severity.intersection({
        ...LogPalette.domains.values,
        ...LogPalette.hashPool,
      }),
    ).isEmpty();
  });

  test('pre-defined layer colors are pairwise distinct', () {
    final colors = LogPalette.domains.values.toList();
    check(colors.toSet()).length.equals(colors.length);
  });

  test('levelColor colors severities; low levels keep the default', () {
    check({
      for (final level in <ChirpLogLevel>[
        .trace,
        .debug,
        .info,
        .notice,
        .success,
        .warning,
        .error,
        .critical,
        .wtf,
      ])
        level.name: LogPalette.levelColor(level),
    }).deepEquals({
      'trace': null,
      'debug': null,
      'info': null,
      'notice': null,
      'success': LogPalette.success,
      'warning': LogPalette.warning,
      'error': LogPalette.error,
      'critical': LogPalette.critical,
      'wtf': LogPalette.critical,
    });
  });

  test('resolve: override beats the declared layer color, which beats '
      'colorFor', () {
    const name = 'PaletteResolve';
    Chirp.root = ChirpLogger();
    addTearDown(() => Chirp.root = null);
    const LogLayer(name, color: Ansi256.green3_34).info('registers');

    check(LogPalette.colorFor(name)).not((it) => it.equals(Ansi256.green3_34));
    check(LogPalette.resolve(name)).equals(Ansi256.green3_34);
    check(LogPalette.resolve(name, overrides: {name: Ansi256.springGreen4_29}))
        .equals(Ansi256.springGreen4_29);
  });
}
