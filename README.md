# stratalog

Opinionated structured logging for Dart & Flutter, built on [chirp](https://pub.dev/packages/chirp). Melos monorepo — the core is pure Dart; every integration is its own package so its dependency stays out of your graph:

| Package | Taps |
|---|---|
| [`stratalog`](packages/stratalog) | core: layers, palette, formatter, crash-reporter boundary |
| [`stratalog_dio`](packages/stratalog_dio) | Dio HTTP client |
| [`stratalog_drift`](packages/stratalog_drift) | Drift database statements |
| [`stratalog_grpc`](packages/stratalog_grpc) | gRPC clients |
| [`stratalog_connectrpc`](packages/stratalog_connectrpc) | ConnectRPC transports (Connect / gRPC / gRPC-Web) |
| [`stratalog_riverpod`](packages/stratalog_riverpod) | Riverpod providers & mutations |
| [`stratalog_bloc`](packages/stratalog_bloc) | bloc/cubit lifecycles & transitions |
| [`stratalog_auto_route`](packages/stratalog_auto_route) | auto_route navigation |
| [`stratalog_firebase_auth`](packages/stratalog_firebase_auth) | FirebaseAuth incl. OAuth2 providers |
| [`stratalog_crashlytics`](packages/stratalog_crashlytics) | Firebase Crashlytics crash reporting |
| [`stratalog_sentry`](packages/stratalog_sentry) | Sentry crash reporting |
| [`stratalog_firebase_analytics`](packages/stratalog_firebase_analytics) | FirebaseAnalytics event mirroring |
| [`tools/strata`](tools/strata) | terminal viewer with foldable JSON (Go) |

Start with the [core package README](packages/stratalog/README.md). `Network`/`Storage` records print gutter-free by default — copyable SQL and JSON — see [Copyable payloads](packages/stratalog/README.md#copyable-payloads).

## Install

The Dart packages are not on pub.dev. Depend on each one through git, all pinned to the commit of one release tag:

```yaml
dependencies:
  stratalog:
    git:
      url: https://github.com/esenmx/stratalog.git
      path: packages/stratalog
      ref: <commit SHA> # v1.0.0
  stratalog_dio:
    git:
      url: https://github.com/esenmx/stratalog.git
      path: packages/stratalog_dio
      ref: <commit SHA> # v1.0.0
```

Print the full commit SHA of a tag:

```sh
git ls-remote https://github.com/esenmx/stratalog.git refs/tags/v1.0.0
```

`ref: v1.0.0` fails to resolve when an app lists both `stratalog` and an integration: pub turns the integration's `path: ../stratalog` into a git dependency on the full SHA, and a tag, branch or short SHA counts as a different source even for the same commit.

## strata

`strata` is a terminal viewer and CLI inspector for `stratalog` records. In debug and profile builds, `configureLogging()` posts every record as JSON on the `stratalog` VM service stream (across all isolates, with payloads unelided) and buffers the last 1000 per isolate for late-attaching viewers. Release builds never post.

```sh
go install github.com/esenmx/stratalog/tools/strata@latest
```

Run it from the Flutter or Dart app directory:

```sh
flutter run --vmservice-out-file=.flutter.vmservice   # writes the service URI
strata                           # TUI on ./.flutter.vmservice ($STRATA_TARGET / $VM_SERVICE_URI fallback)
strata path/to/flutter.log       # URI file, --write-service-info JSON, or flutter/dart run stdout log
strata ws://127.0.0.1:PORT/TOKEN=/ws
strata --once --json > run.jsonl # snapshot buffered history as lossless NDJSON and exit
strata run.jsonl                 # open a saved .jsonl/.ndjson capture in the TUI (or `-` for stdin)
strata --plain -l warning -L Network,Storage -g timeout   # script/agent CLI filtering (auto-plain when piped)
strata --plain --wait             # CLI modes fail at once on a missing target; --wait polls for it
```

A `--plain`/`--json` stream ends with exit 0 and `strata: target disconnected` on stderr when the app goes away. `--once` exits 1 when no isolate serves buffered history.

When the app hot-restarts or relaunches, `strata` keeps its records, reconnects once the target holds the new URI, and marks the restart with a divider (worker isolates log inline with `@isolate` badges).

| Key | Action |
|---|---|
| `↑`/`↓` (`k`/`j`) | on a record: previous / next record, first scrolling through the current record's rows below the screen (or its header above); inside a record: previous / next row |
| `→` (`l`) | on a record: open one level deeper per press, starting collapsed; once fully open, step onto its first expandable row, or its first row when none is. Inside: open the row, or step into it the same way |
| `←` (`h`) | on a record: close its deepest open level, then the record; inside: close the row, or go up to its parent |
| `Enter`/`Space` | on a record: expand or collapse the whole record; inside: open or close the row |
| `Tab`/`Shift-Tab` | jump to the next / previous expandable row: records with a body, and nested objects, arrays, multi-line strings and stacks inside expanded records |
| `Esc` | one step per press: close the key help bar, end the selection, go from inside a record back to its header, clear the filter |
| `PgUp`/`PgDn`, mouse wheel | page / scroll without skipping a line; the cursor stays on records unless it was inside one. Under wrap, a row taller than the screen takes the cursor and scrolls through first (status shows `line a-b/n`) |
| `E` | expand or collapse every record; while expanded (status shows `expanded`), new records arrive fully open |
| `w` | toggle soft-wrapping for long messages, URLs, and scalar strings |
| `v` | start a range selection at the current record, or end it: it spans every visible record through the cursor's (status shows `n selected`). Following stops, and `End` only jumps; changing the filter, layers or level, or `c`, ends it |
| `y` / `Y` | copy focused record/value/node/caller/error/stack (`y`) or raw `record_v1` JSON (`Y`) to clipboard; with a selection, copy every selected record and end the selection: as text, a blank line between (`y`), or as one JSON line each (`Y`) |
| `/` (`n`/`N`, `Esc`) | substring filter with match highlighting (`n`/`N` next/prev hit; `Esc` clears anchored on current record) |
| `f` / `F` | toggle layer filter chips (`←`/`→` move, `1`–`9` / `Space` toggle, `a` all); `F` clears layer filter |
| `L` | cycle minimum chirp level (`trace` → `debug` → `info` → `notice` → `success` → `warning` → `error` → `critical` → `wtf`) |
| `End` (`G`), `Home` (`g`) | jump to the end and follow (under wrap, a last row taller than the screen shows its last screenful); jump to the top |
| `c`, `?`, `q`/`Ctrl-C` | clear, toggle key help bar, quit |

Colors follow [Catppuccin](https://github.com/catppuccin/palette): Mocha on dark terminals, Latte (darkened where needed for WCAG AA) on light ones, picked from the background the terminal reports at startup. Layer badges are Mocha pastels under dark text on either.

To leave the stream out, call `configureLogging(vmStream: false)`.

## Development

```sh
dart pub get           # resolves the whole workspace
dart run melos analyze
dart run melos test
```

Try the strata TUI without an app: `make -C tools/strata demo` opens a capture covering every case (layer badges, levels, nested data, errors with stacks, rows taller than the screen, paging).

### Release tags

One tag, `vX.Y.Z`, covers every Dart package; the `version:` in each pubspec does not follow it.

```sh
git tag v1.1.0 <commit> && git push origin v1.1.0   # lightweight, so ls-remote prints the commit itself
```

- Tag a commit before any app pins it. GitHub can delete a commit that no branch or tag reaches, and then `pub get` fails for anyone without it cached.
- Never move or delete a tag.
- Never rewrite history behind a tag.

`tools/strata` is its own Go module, so these tags do not version it: `go install …/tools/strata@latest` follows `main`.
