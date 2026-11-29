import 'package:chirp/chirp.dart';

import 'package:stratalog/src/layers.dart';

/// Contrast-verified ANSI palette.
///
/// Chirp bakes colors to fixed 256-color codes (no terminal-palette remap),
/// so adaptivity comes from the picks themselves: every gutter and level
/// color here passes WCAG contrast >= 3.0 against all four target
/// backgrounds — solarized light `#fdf6e3`, solarized dark `#002b36`, soft
/// gray light `#f2f0eb`, and soft gray dark `#1e1e1e`.
///
/// Layer badges carry their own background, so they ignore the terminal's:
/// a soft pastel ([badgeFor]) under [badgeText], >= 7.0 (WCAG AAA) on every
/// badge. Layer hues follow Catppuccin (github.com/catppuccin/palette) —
/// built-in badges are the nearest ANSI-256 pastels to its Mocha accents, and
/// the strata TUI renders those accents exactly.
///
/// The guarantee is enforced by `test/palette_contrast_test.dart`; sweep
/// candidates with `dart run tool/contrast_report.dart` before changing any
/// pick. Severity owns the red/orange/hot-pink band exclusively — no layer
/// color may reuse it, so a glance at hue always separates *where* from
/// *how bad*.
abstract final class LogPalette {
  /// Severity above `error` — `critical` and `wtf`.
  static const ConsoleColor critical = Ansi256.deepPink1_198;

  /// Severity `error`.
  static const ConsoleColor error = Ansi256.red1_196;

  /// Severity `warning` (and custom levels between warning and error).
  static const ConsoleColor warning = Ansi256.darkOrange3_166;

  /// Severity `success`.
  static const ConsoleColor success = Ansi256.springGreen4_29;

  /// Body text of rendered errors — softer than the [error] heading.
  static const ConsoleColor errorBody = Ansi256.indianRed_167;

  /// `LogLayer.app` gutter color; its badge is the [badges] pastel.
  static const ConsoleColor app = Ansi256.dodgerBlue1_33;

  /// `LogLayer.state` gutter color; its badge is the [badges] pastel.
  static const ConsoleColor state = Ansi256.steelBlue3_68;

  /// `LogLayer.route` gutter color; its badge is the [badges] pastel.
  static const ConsoleColor route = Ansi256.turquoise4_30;

  /// `LogLayer.ui` gutter color; its badge is the [badges] pastel.
  static const ConsoleColor ui = Ansi256.slateBlue1_99;

  /// `LogLayer.network` gutter color; its badge is the [badges] pastel.
  static const ConsoleColor network = Ansi256.deepSkyBlue3_31;

  /// `LogLayer.storage` gutter color; its badge is the [badges] pastel.
  static const ConsoleColor storage = Ansi256.yellow4_100;

  /// `LogLayer.auth` gutter color; its badge is the [badges] pastel.
  static const ConsoleColor auth = Ansi256.chartreuse4_64;

  /// `LogLayer.analytics` gutter color; its badge is the [badges] pastel.
  static const ConsoleColor analytics = Ansi256.deepSkyBlue3_32;

  /// `LogLayer.platform` gutter color; its badge is the [badges] pastel.
  static const ConsoleColor platform = Ansi256.grey54_245;

  /// Gutter color per pre-defined layer name.
  static const domains = <String, ConsoleColor>{
    'App': app,
    'State': state,
    'Route': route,
    'UI': ui,
    'Network': network,
    'Storage': storage,
    'Auth': auth,
    'Analytics': analytics,
    'Platform': platform,
  };

  /// Fallback pool for layers not in [domains]: stable FNV-1a hash of the
  /// layer name indexes into this list, so a custom layer keeps its color
  /// across runs and isolates. Same contrast guarantee as the named picks;
  /// severity-band hues (red/orange/hot-pink) are deliberately absent.
  static const hashPool = <ConsoleColor>[
    IndexedColor(28),
    IndexedColor(30),
    IndexedColor(31),
    IndexedColor(32),
    IndexedColor(33),
    IndexedColor(63),
    IndexedColor(64),
    IndexedColor(65),
    IndexedColor(66),
    IndexedColor(67),
    IndexedColor(68),
    IndexedColor(97),
    IndexedColor(98),
    IndexedColor(99),
    IndexedColor(100),
    IndexedColor(101),
    IndexedColor(102),
    IndexedColor(103),
    IndexedColor(129),
    IndexedColor(132),
    IndexedColor(133),
    IndexedColor(134),
    IndexedColor(135),
    IndexedColor(162),
    IndexedColor(163),
    IndexedColor(164),
    IndexedColor(165),
    IndexedColor(169),
    IndexedColor(244),
    IndexedColor(245),
  ];

  /// Severity color, or `null` for levels that should render in the
  /// terminal's default foreground (trace/debug/info/notice).
  static ConsoleColor? levelColor(ChirpLogLevel level) {
    if (level > .error) return critical;
    if (level >= .error) return error;
    if (level >= .warning) return warning;
    if (level == .success) return success;
    return null;
  }

  /// Stable color for an arbitrary layer [name] — [domains] first, then the
  /// [hashPool] via FNV-1a (Dart's `String.hashCode` is not guaranteed
  /// stable across runs).
  static ConsoleColor colorFor(String? name) {
    if (name == null) return app;
    final listed = domains[name];
    if (listed != null) return listed;
    return hashPool[_fnv1a(name) % hashPool.length];
  }

  /// Gutter color for the layer [name]: `null` → [app], then
  /// [overrides], then the color declared on the `LogLayer`, then [colorFor].
  ///
  /// The one resolution every sink shares — `StructuredLogFormatter` passes
  /// its merged domain map, `VmStreamWriter` the same merge.
  static ConsoleColor resolve(
    String? name, {
    Map<String, ConsoleColor> overrides = const {},
  }) {
    if (name == null) return app;
    return overrides[name] ?? LogLayer.declaredColorOf(name) ?? colorFor(name);
  }

  /// Text on every layer badge — a soft near-black, >= 7.0 on any
  /// [badgeFor] background.
  static const ConsoleColor badgeText = Ansi256.grey11_234;

  /// Badge backgrounds of the pre-defined layers: the nearest ANSI-256
  /// pastels to their Catppuccin Mocha accents (blue, lavender, teal, mauve,
  /// sapphire, yellow, green, sky, subtext1).
  static const badges = <String, ConsoleColor>{
    'App': Ansi256.skyBlue2_111,
    'State': Ansi256.lightSteelBlue_147,
    'Route': Ansi256.darkSlateGray3_116,
    'UI': Ansi256.plum2_183,
    'Network': Ansi256.steelBlue1_81,
    'Storage': Ansi256.navajoWhite1_223,
    'Auth': Ansi256.darkSeaGreen3_150,
    'Analytics': Ansi256.skyBlue1_117,
    'Platform': Ansi256.grey78_251,
  };

  /// Badge background for layer [name] painted [accent]: the pre-defined
  /// layer's [badges] entry while [accent] is still its [domains] default,
  /// else [accent] lifted to a pastel of its hue family — each channel snaps
  /// to its nearest xterm cube level, then rises into the cube's upper half
  /// (>= 175), which keeps [badgeText] at >= 7.0. The strata TUI lifts
  /// custom layers by the same rule.
  static ConsoleColor badgeFor(String? name, ConsoleColor accent) {
    final key = name ?? 'App';
    final named = badges[key];
    if (named != null && domains[key] == accent) return named;
    int lift(int v) => v < 115 ? 3 : (v < 195 ? 4 : 5);
    return IndexedColor(
      16 + 36 * lift(accent.r) + 6 * lift(accent.g) + lift(accent.b),
    );
  }

  /// [c] as a `#rrggbb` hex string (lowercase, zero-padded).
  static String hex(ConsoleColor c) =>
      '#${_hex2(c.r)}${_hex2(c.g)}${_hex2(c.b)}';

  static String _hex2(int v) => v.toRadixString(16).padLeft(2, '0');

  static int _fnv1a(String s) {
    var hash = 0x811c9dc5;
    for (final unit in s.codeUnits) {
      hash ^= unit;
      hash = (hash * 0x01000193) & 0xFFFFFFFF;
    }
    return hash;
  }
}
