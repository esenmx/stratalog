package ui

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/cursor"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/samber/lo"
	"pgregory.net/rapid"

	"github.com/esenmx/stratalog/tools/strata/record"
	"github.com/esenmx/stratalog/tools/strata/vmservice"
)

var at = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func appBoot() record.Record {
	return record.Record{
		V: 1, Seq: 1, Time: at, Level: "info", Severity: 200, Layer: "App",
		Color: "#0087af", OnColor: "#ffffff",
		File: "strata_demo", Line: 13, Method: "main",
		Message: "demo boot",
	}
}

func network() record.Record {
	return record.Record{
		V: 1, Seq: 2, Time: at, Level: "info", Severity: 200, Layer: "Network",
		Color: "#875fff", OnColor: "#ffffff",
		File: "api_client", Line: 87, Method: "fetchUser",
		Message: "← 200 GET https://api.example.com/users/42",
		Data:    json.RawMessage(`{"status":200,"body":{"id":42,"name":"Jane","tags":["a","b"]}}`),
	}
}

func stateTrace() record.Record {
	return record.Record{
		V: 1, Seq: 3, Time: at, Level: "trace", Severity: 0, Layer: "State",
		File: "cart_notifier", Line: 21,
		Message: "demo state",
		Data:    json.RawMessage(`{"cart":{"items":3}}`),
	}
}

// newModel is a 120x20 model holding recs, following as on startup.
func newModel(t *testing.T, recs ...record.Record) *Model {
	t.Helper()
	return sizedModel(t, 120, 20, recs...)
}

// sizedModel is a w x h model holding recs, following as on startup.
func sizedModel(t *testing.T, w, h int, recs ...record.Record) *Model {
	t.Helper()
	m := NewWithOptions(Options{Target: "./.flutter.vmservice"})
	send(m, tea.WindowSizeMsg{Width: w, Height: h})
	for _, r := range recs {
		send(m, RecordMsg(vmservice.Item{Rec: r}, 0))
	}
	return m
}

// networks is n network() records with seqs 1…n.
func networks(n int) []record.Record {
	return lo.Times(n, func(i int) record.Record {
		r := network()
		r.Seq = int64(i + 1)
		return r
	})
}

// numbered is n appBoot copies with seqs from+1 on and messages
// fmt.Sprintf(format, from+i).
func numbered(format string, from, n int) []record.Record {
	return lo.Times(n, func(i int) record.Record {
		r := appBoot()
		r.Seq = int64(from + i + 1)
		r.Message = fmt.Sprintf(format, from+i)
		return r
	})
}

func send(m *Model, msgs ...tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	for _, msg := range msgs {
		_, cmd = m.Update(msg)
	}
	return cmd
}

func key(name string) tea.KeyPressMsg {
	switch name {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	}
	r := []rune(name)[0]
	return tea.KeyPressMsg{Code: r, Text: name}
}

// stepInside moves the cursor from its fully open record's header onto the
// first body row by keys: → onto the first expandable row, then ↑ to the top.
func stepInside(t *testing.T, m *Model) {
	t.Helper()
	send(m, key("right"))
	for !m.onHeader() && m.rows[m.cursor-1].kind != rowHeader {
		send(m, key("up"))
	}
	if m.onHeader() {
		t.Fatal("→ did not step inside the record")
	}
}

func keys(names ...string) []tea.Msg {
	return lo.Map(names, func(n string, _ int) tea.Msg { return key(n) })
}

func typed(s string) []tea.Msg {
	return lo.Map([]rune(s), func(r rune, _ int) tea.Msg { return key(string(r)) })
}

func filterBy(q string) []tea.Msg { return slices.Concat(keys("/"), typed(q), keys("enter")) }

func screen(m *Model) string { return ansi.Strip(m.View().Content) }

func TestBareCallerRecordShowsNoFakeDisclosureTriangle(t *testing.T) {
	m := newModel(t, appBoot(), network())
	s := screen(m)
	// appBoot has File/Line/Method as every real record does, without Data/Error/Stack:
	// it must NOT render a fake ▸ triangle, while network() with Data MUST render ▸ and its vital preview.
	if strings.Contains(s, "▸  App ") {
		t.Errorf("bare one-line record with caller info rendered fake ▸:\n%s", s)
	}
	if !strings.Contains(s, "▸  Network ") || !strings.Contains(s, "status: 200") {
		t.Errorf("Network record missing ▸ or vital preview:\n%s", s)
	}
}

func TestRightOpensRecordOneLevelPerPress(t *testing.T) {
	m := newModel(t, appBoot(), network())
	if strings.Contains(screen(m), "body:") {
		t.Fatal(`"body:" shown before opening`)
	}

	send(m, key("right"))

	s := screen(m)
	if !strings.Contains(s, "body: {…} 3 keys") {
		t.Errorf("opened record lacks a closed body row:\n%s", s)
	}
	if strings.Contains(s, `"Jane"`) {
		t.Errorf("nested body opened too:\n%s", s)
	}

	send(m, key("right")) // next level: body opens
	s = screen(m)
	if !strings.Contains(s, `name: "Jane"`) {
		t.Errorf("opening body did not show its keys:\n%s", s)
	}
	if strings.Contains(s, "{…}") || strings.Contains(s, "3 keys") {
		t.Errorf("open body still shows its closed summary:\n%s", s)
	}
}

func TestDisclosureGlyphsTrackOpenState(t *testing.T) {
	m := newModel(t, network())
	send(m, key("right"))
	if s := screen(m); !strings.Contains(s, "▾  Network ") || !strings.Contains(s, "▸ body: {…} 3 keys") {
		t.Errorf("open record wants ▾ header and ▸ closed body:\n%s", s)
	}
	send(m, key("right"))
	if s := screen(m); !strings.Contains(s, "▾ body:") || strings.Contains(s, "▸ name:") || strings.Contains(s, "▾ name:") {
		t.Errorf("open body wants ▾ and no glyph on its scalar keys:\n%s", s)
	}
}

func TestOpenRowsDropTheirClosedSummary(t *testing.T) {
	r := network()
	r.Data = json.RawMessage(`{"tags":["a","b"],"sql":"SELECT *\nFROM users"}`)
	r.Stack = "#0 main (a.dart:1)\n#1 run (b.dart:2)"
	m := newModel(t, r)
	send(m, key("E"))
	s := screen(m)
	for _, gone := range []string{"[…]", "2 items", "(2 lines)"} {
		if strings.Contains(s, gone) {
			t.Errorf("fully open record still shows %q:\n%s", gone, s)
		}
	}
	for _, want := range []string{"tags:", `"a"`, "sql:", "FROM users", "Stack Trace:", "run (b.dart:2)"} {
		if !strings.Contains(s, want) {
			t.Errorf("fully open record lacks %q:\n%s", want, s)
		}
	}
}

func TestWrapAndYankUnelidedValues(t *testing.T) {
	long := "https://api.example.com/v1/organizations/org_999/projects/proj_888/deployments/dep_777/logs?cursor=abcdef1234567890"
	r := network()
	r.Data = json.RawMessage(fmt.Sprintf(`{"url":%q}`, long))
	m := sizedModel(t, 60, 20, r)
	send(m, key("enter"))

	if strings.Contains(screen(m), "cursor=abcdef1234567890") {
		t.Fatal("expected long URL to truncate before wrap toggle")
	}

	send(m, key("w"))
	if s := screen(m); !strings.Contains(strings.ReplaceAll(s, "\n", ""), "cursor=abcdef1234567890") {
		t.Errorf("wrap toggle did not reveal full URL:\n%s", s)
	}

	// Move cursor onto url node (header -> caller -> url) and yank with y.
	send(m, keys("g", "down", "down")...)
	cmd := send(m, key("y"))
	if cmd == nil {
		t.Fatal("y on scalar node returned nil Cmd, want SetClipboard")
	}
	if s := screen(m); !strings.Contains(s, "copied") {
		t.Errorf("status bar missing copied notice:\n%s", s)
	}
}

func TestYankCopiesTheFocusedRowsText(t *testing.T) {
	r := network()
	r.Error = "boom\nsecond"
	r.Stack = "#0 main\n#1 run"
	for name, tc := range map[string]struct {
		key  string
		kind rowKind
		node string   // the row's node key, when it has one
		want string   // exact clipboard text; "" = nothing copied
		has  []string // substrings instead, for text with a local time
	}{
		"caller":                  {key: "y", kind: rowCaller, want: "api_client:87 fetchUser"},
		"string node copies raw":  {key: "y", kind: rowNode, node: "name", want: "Jane"},
		"array node copies JSON":  {key: "y", kind: rowNode, node: "tags", want: "[\n  \"a\",\n  \"b\"\n]"},
		"error label":             {key: "y", kind: rowErrorLabel, want: r.Error},
		"error line":              {key: "y", kind: rowErrorText, want: r.Error},
		"stack label":             {key: "y", kind: rowStackLabel, want: r.Stack},
		"stack line":              {key: "y", kind: rowStackLine, want: r.Stack},
		"header describes it all": {key: "y", kind: rowHeader, has: []string{"[Network] info: ← 200 GET", "\ndata: {\n  \"status\": 200,", "\nerror: boom\nsecond\n#0 main\n#1 run"}},
		"Y copies record JSON":    {key: "Y", kind: rowCaller, want: string(r.JSON())},
		"divider copies nothing":  {key: "y", kind: rowDivider},
	} {
		t.Run(name, func(t *testing.T) {
			m := newModel(t, r)
			send(m, RecordMsg(vmservice.Item{Rec: appBoot(), Restarted: true}, 0))
			send(m, keys("g", "enter")...)
			switch tc.kind {
			case rowHeader:
			case rowDivider: // keys never rest on a divider; place the cursor
				m.cursor = slices.IndexFunc(m.rows, func(r row) bool { return r.kind == rowDivider })
			default:
				stepInside(t, m)
			}
			at := func() bool {
				cur := m.rows[m.cursor]
				return cur.kind == tc.kind && (tc.node == "" || cur.node.Key == tc.node)
			}
			for range len(m.rows) {
				if at() {
					break
				}
				send(m, key("down"))
			}
			if !at() {
				t.Fatalf("no %v row %q", tc.kind, tc.node)
			}
			got := clip(send(m, key(tc.key)))
			for _, sub := range tc.has {
				if !strings.Contains(got, sub) {
					t.Errorf("copied %q, want it to contain %q", got, sub)
				}
			}
			if tc.has == nil && got != tc.want {
				t.Errorf("copied %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOptionsSeedFiltersAndReplayMode(t *testing.T) {
	for name, tc := range map[string]struct {
		opts         Options
		msgs         []tea.Msg
		rows         int
		follow       bool
		shows, hides []string
	}{
		"layer names match any case":    {opts: Options{Layers: map[string]bool{"Network": true, "State": false}}, rows: 1, follow: true, shows: []string{"layers:network"}},
		"query is trimmed, any case":    {opts: Options{Query: " JANE "}, rows: 1, follow: true, shows: []string{"/jane"}},
		"level clamps to the last":      {opts: Options{Level: 99}, rows: 0, follow: true, shows: []string{"≥wtf"}},
		"replay starts unfollowed":      {opts: Options{Replay: true}, rows: 3, shows: []string{"replay: cap.jsonl"}, hides: []string{"following"}},
		"clear keeps replay unfollowed": {opts: Options{Replay: true}, msgs: keys("c"), shows: []string{"no records in cap.jsonl"}},
		"connected, cleared":            {msgs: []tea.Msg{ConnMsg(Connected, "ws://a/ws", 0), key("c")}, follow: true, shows: []string{"connected, no records yet"}},
	} {
		t.Run(name, func(t *testing.T) {
			tc.opts.Target = "cap.jsonl"
			m := NewWithOptions(tc.opts)
			send(m, tea.WindowSizeMsg{Width: 120, Height: 20})
			for _, r := range []record.Record{appBoot(), network(), stateTrace()} {
				send(m, RecordMsg(vmservice.Item{Rec: r}, 0))
			}
			send(m, tc.msgs...)
			if len(m.rows) != tc.rows || m.follow != tc.follow {
				t.Errorf("rows = %d, follow = %v; want %d, %v", len(m.rows), m.follow, tc.rows, tc.follow)
			}
			s := screen(m)
			for _, want := range tc.shows {
				if !strings.Contains(s, want) {
					t.Errorf("screen lacks %q:\n%s", want, s)
				}
			}
			for _, hide := range tc.hides {
				if strings.Contains(s, hide) {
					t.Errorf("screen shows %q:\n%s", hide, s)
				}
			}
		})
	}
}

func TestFilterEscAnchorsCursorOnSelectedRecord(t *testing.T) {
	r1 := appBoot()
	r1.Message = "boot 1"
	r2 := network()
	r3 := stateTrace()
	m := newModel(t, r1, r2, r3)

	send(m, filterBy("Jane")...)

	if len(m.rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(m.rows))
	}

	// Clearing filter with Esc must keep cursor anchored on network() (row 1),
	// NOT jump to row 0 (boot 1).
	send(m, key("esc"))
	if len(m.rows) != 3 {
		t.Fatalf("rows after esc = %d, want 3", len(m.rows))
	}
	if cur, ok := m.current(); !ok || cur.entry.Rec.Layer != "Network" {
		t.Errorf("cursor after Esc landed on %+v, want Network record", cur)
	}
}

func TestFilterOrphanedDividersHiddenWhenZeroRecordsMatch(t *testing.T) {
	m := newModel(t, appBoot())
	r := appBoot()
	r.Seq = 1
	r.Message = "after restart"
	send(m, RecordMsg(vmservice.Item{Rec: r, Restarted: true}, 0))

	send(m, filterBy("nonexistent")...)

	s := screen(m)
	if strings.Contains(s, restartedLabel) || !strings.Contains(s, "no records match") {
		t.Errorf("zero-match filter showed orphaned divider instead of 'no records match':\n%s", s)
	}
}

func TestLayerFilterTogglesLayers(t *testing.T) {
	m := newModel(t, appBoot(), network(), stateTrace())

	// Open layer bar with 'f', toggle index 2 ("Network": App=1, Network=2, State=3), close.
	send(m, keys("f", "2", "enter")...)
	s := screen(m)
	if !strings.Contains(s, "GET https://api.example.com/users/42") {
		t.Errorf("Network hidden when selected:\n%s", s)
	}
	if strings.Contains(s, "demo boot") || strings.Contains(s, "demo state") {
		t.Errorf("unselected layers still visible:\n%s", s)
	}

	// 'F' clears layer filter.
	send(m, key("F"))
	if len(m.rows) != 3 {
		t.Errorf("rows after F = %d, want 3", len(m.rows))
	}
}

func TestLayerBarKeys(t *testing.T) {
	for name, tc := range map[string]struct {
		keys     []string
		cursor   int
		layers   []string
		layering bool
	}{
		"left wraps to the last layer":   {keys: []string{"left", "space"}, cursor: 2, layers: []string{"state"}, layering: true},
		"right wraps to the first":       {keys: []string{"3", "right", "space"}, cursor: 0, layers: []string{"app", "state"}, layering: true},
		"a clears every selection":       {keys: []string{"1", "2", "a"}, cursor: 1, layering: true},
		"digit past the list is a no-op": {keys: []string{"9"}, layering: true},
		"esc closes the bar":             {keys: []string{"esc"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := newModel(t, appBoot(), network(), stateTrace())
			send(m, keys(append([]string{"f"}, tc.keys...)...)...)
			if got := slices.Sorted(maps.Keys(m.layers)); m.layerCursor != tc.cursor || !slices.Equal(got, tc.layers) || m.layering != tc.layering {
				t.Errorf("cursor %d, layers %v, bar open %v; want %d, %v, %v", m.layerCursor, got, m.layering, tc.cursor, tc.layers, tc.layering)
			}
		})
	}
}

func TestHiddenCursorRecordMovesToTheNextLaterRecord(t *testing.T) {
	recs := numbered("a%d", 0, 3)
	m := newModel(t, recs[0], network(), recs[1], stateTrace(), recs[2])
	send(m, keys("g", "down", "f", "1", "enter")...) // cursor on Network, keep only App
	if r, ok := m.current(); !ok || r.entry.Rec.Message != "a1" {
		t.Errorf("cursor on %+v (ok %v) after its record was filtered out, want the next App record a1", r.entry, ok)
	}
}

func TestMatchJumpVisitsMatchingHeadersOnlyAndWraps(t *testing.T) {
	hit1, hit2, miss := appBoot(), appBoot(), appBoot()
	hit1.Message, hit1.Data = "hit one", json.RawMessage(`{"k":1}`)
	hit2.Message, miss.Message = "hit two", "miss"
	m := newModel(t, hit1, miss, hit2)
	send(m, filterBy("hit")...)
	send(m, keys("g", "enter")...) // hit one opens: its caller and k rows match too
	for i, step := range [][2]string{{"n", "hit two"}, {"n", "hit one"}, {"N", "hit two"}, {"N", "hit one"}} {
		send(m, key(step[0]))
		if r, _ := m.current(); r.kind != rowHeader || r.entry.Rec.Message != step[1] {
			t.Fatalf("step %d (%s): cursor on a %v row of %q, want the %q header", i, step[0], r.kind, r.entry.Rec.Message, step[1])
		}
	}
	send(m, key("esc"))
	before := m.cursor
	if send(m, key("n")); m.cursor != before {
		t.Errorf("n with no query moved the cursor from %d to %d", before, m.cursor)
	}
}
func TestFilterInputSwallowsCommandKeys(t *testing.T) {
	m := newModel(t, appBoot(), network())

	send(m, key("/"))
	cmd := send(m, typed("qce")...)

	if m.filter.Value() != "qce" {
		t.Errorf("filter = %q, want %q", m.filter.Value(), "qce")
	}
	if m.records != 2 {
		t.Errorf("records = %d after typing c, want 2 (not cleared)", m.records)
	}
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Error("typing q in the filter quit")
		}
	}
}

func TestFollowTracksNewRecordsAndClearRestoresFollow(t *testing.T) {
	m := newModel(t, appBoot(), network())
	if !m.follow {
		t.Fatal("not following on startup")
	}

	send(m, key("up"))
	if m.follow {
		t.Error("up kept follow")
	}

	// Right arrow on non-openable appBoot must NOT break follow once re-enabled.
	m2 := newModel(t, appBoot())
	send(m2, key("right"))
	if !m2.follow {
		t.Error("right on non-openable row cleared follow")
	}

	// Clear ('c') after scrolling up must restore follow.
	send(m, key("c"))
	if !m.follow {
		t.Error("c did not restore follow")
	}

	send(m, RecordMsg(vmservice.Item{Rec: appBoot()}, 0))
	send(m, RecordMsg(vmservice.Item{Rec: stateTrace()}, 0))
	if last := len(m.rows) - 1; m.cursor != last {
		t.Errorf("cursor = %d after a new record, want last row %d", m.cursor, last)
	}
	if s := screen(m); !strings.Contains(s, "❯ ▸  State ") {
		t.Errorf("cursor not drawn on the new record:\n%s", s)
	}
}

func TestUpStopsFollowAndKeepsPosition(t *testing.T) {
	m := newModel(t, appBoot(), network())
	send(m, key("up"))
	pos := m.cursor

	send(m, RecordMsg(vmservice.Item{Rec: stateTrace()}, 0))

	if m.follow || m.cursor != pos {
		t.Errorf("follow = %v, cursor = %d; want false, %d", m.follow, m.cursor, pos)
	}
}

func TestLevelCycleCoversChirpLevelsIncludingCritical(t *testing.T) {
	crit := appBoot()
	crit.Level = "critical"
	crit.Severity = 600
	crit.Message = "zone crash"
	errRec := appBoot()
	errRec.Level = "error"
	errRec.Severity = 500
	errRec.Message = "non-fatal err"

	m := newModel(t, appBoot(), stateTrace(), errRec, crit)
	send(m, key("L")) // ≥debug
	if strings.Contains(screen(m), "demo state") || !strings.Contains(screen(m), "≥debug") {
		t.Errorf("trace visible at ≥debug:\n%s", screen(m))
	}

	// Cycle up to ≥critical (index 7: trace=0, debug=1, info=2, notice=3, success=4, warning=5, error=6, critical=7).
	send(m, slices.Repeat(keys("L"), 6)...)
	s := screen(m)
	if !strings.Contains(s, "≥critical") || !strings.Contains(s, "zone crash") || strings.Contains(s, "non-fatal err") {
		t.Errorf("≥critical did not isolate critical record:\n%s", s)
	}
}

func TestLeftClosesThenJumpsToParent(t *testing.T) {
	m := newModel(t, network())
	send(m, keys("right", "tab", "enter", "down")...) // open, jump to body, open it, body.id

	if r, _ := m.current(); r.kind != rowNode || r.node.Key != "id" {
		t.Fatalf("cursor on %+v, want body.id", r)
	}
	send(m, key("left"))
	if r, _ := m.current(); r.node == nil || r.node.Key != "body" {
		t.Fatalf("left from id landed on %+v, want body", r)
	}
	send(m, key("left")) // closes body
	if strings.Contains(screen(m), `"Jane"`) {
		t.Error("left on open body did not close it")
	}
	send(m, keys("left", "left")...) // body → header, header closes
	if r, _ := m.current(); r.kind != rowHeader || r.entry.Open {
		t.Errorf("cursor on %+v, want the closed header", r)
	}
}

func TestFoldKeysStepDepthFromHeaderAndRowsInside(t *testing.T) {
	m := newModel(t, network())
	for i, step := range []struct {
		key, at string // at: the cursor row's node key, or its kind
		rows    int
	}{
		{"right", "header", 4}, // level 1: caller, status, body
		{"right", "header", 7}, // level 2: id, name, tags
		{"right", "header", 9}, // level 3: a, b
		{"right", "body", 9},   // full depth: steps onto the first expandable row
		{"right", "tags", 9},   // open body: onto its first expandable row
		{"left", "tags", 7},    // inside, keys act on the row: closes tags
		{"left", "body", 7},    // then its parent
		{"esc", "header", 7},   // back to the header
		{"left", "header", 4},  // closes the deepest level
		{"left", "header", 1},  // then the record
		{"enter", "header", 9}, // the whole record
		{"space", "header", 1}, // and closed again
		{"right", "header", 4}, // reopens collapsed, not where it left off
		{"tab", "body", 4},     // next expandable row
		{"up", "status", 4},    // inside, up walks rows
		{"up", "caller", 4},
		{"up", "header", 4},
		{"tab", "body", 4},
		{"enter", "body", 7},       // toggles the row
		{"shift+tab", "header", 7}, // previous expandable row
	} {
		send(m, key(step.key))
		r, _ := m.current()
		at := map[rowKind]string{rowHeader: "header", rowCaller: "caller"}[r.kind]
		if r.node != nil {
			at = r.node.Key
		}
		if at != step.at || len(m.rows) != step.rows {
			t.Fatalf("step %d (%s): cursor on %s with %d rows, want %s with %d", i, step.key, at, len(m.rows), step.at, step.rows)
		}
	}
}

func TestToggleAllOpensEveryRecordAndLaterArrivals(t *testing.T) {
	m := newModel(t, network(), appBoot(), stateTrace())

	send(m, key("E"))
	if s := screen(m); !strings.Contains(s, `1: "b"`) || !strings.Contains(s, "items") {
		t.Errorf("E did not open every record:\n%s", s)
	}
	if !strings.Contains(m.statusText(), "expanded") {
		t.Errorf("status line %q lacks the expanded marker", m.statusText())
	}

	late := stateTrace()
	late.Seq, late.Data = 4, json.RawMessage(`{"late":{"deep":true}}`)
	send(m, RecordMsg(vmservice.Item{Rec: late}, 0))
	if s := screen(m); !strings.Contains(s, "deep") {
		t.Errorf("record arriving under E did not open fully:\n%s", s)
	}

	send(m, key("E"))
	headers := lo.CountBy(m.rows, func(r row) bool { return r.kind == rowHeader })
	if len(m.rows) != headers || headers != 4 {
		t.Errorf("second E left %d rows for %d headers; want 4 header rows only", len(m.rows), headers)
	}
	if m.cursor != len(m.rows)-1 {
		t.Errorf("following cursor at %d after collapse, want last row %d", m.cursor, len(m.rows)-1)
	}

	send(m, RecordMsg(vmservice.Item{Rec: network()}, 0))
	if got := m.rows[len(m.rows)-1].kind; got != rowHeader || len(m.rows) != 5 {
		t.Errorf("record after collapse-all arrived open (%d rows)", len(m.rows))
	}
}

func TestToggleAllKeepsCursorScreenRow(t *testing.T) {
	recs := networks(12)
	m := newModel(t, recs...)
	send(m, key("g"))
	for range 8 {
		send(m, key("down"))
	}
	cur, screenRow := m.rows[m.cursor].entry, m.cursor-m.offset
	if screenRow != 8 {
		t.Fatalf("setup screenRow = %d, want 8", screenRow)
	}

	for _, step := range []string{"expand", "collapse"} {
		send(m, key("E"))
		if r := m.rows[m.cursor]; r.entry != cur || r.kind != rowHeader {
			t.Fatalf("%s: cursor left its record header", step)
		}
		if got := m.cursor - m.offset; got != screenRow {
			t.Errorf("%s: cursor screen row %d, want %d", step, got, screenRow)
		}
	}
}

func TestControlCharactersNeverLeakFromDataKeysOrErrors(t *testing.T) {
	evil := appBoot()
	evil.Data = json.RawMessage("{\"k\\u001b]52;c;aGVsbG8=\\u0007\\nline2\": \"v\u009b2J\"}")
	evil.Error = "err\x1b[2J"
	m := newModel(t, evil)
	send(m, key("enter"))
	send(m, ConnMsg(Disconnected, "bad\nline\x1b[2J", 0))

	raw := ansi.Strip(m.View().Content)
	if strings.ContainsFunc(strings.ReplaceAll(raw, "\n", ""), controlRune) {
		t.Fatalf("control rune leaked into stripped view:\n%q", raw)
	}
	if strings.Contains(m.View().Content, "\x1b]52;") {
		t.Fatalf("OSC 52 sequence from JSON key leaked into raw terminal output:\n%q", m.View().Content)
	}
	// View height must equal m.height (status bar pinned at bottom, no extra \n from keys/errors).
	if lines := strings.Split(screen(m), "\n"); len(lines) != m.height {
		t.Errorf("screen has %d lines, want exact height %d:\n%s", len(lines), m.height, screen(m))
	}
}

func TestReconnectKeepsRecordsAndDividesOnlyOnRestart(t *testing.T) {
	m := newModel(t)
	send(m, ConnMsg(Connected, "ws://a/ws", 0), RecordMsg(vmservice.Item{Rec: appBoot()}, 0))
	send(m, ConnMsg(Disconnected, "connection lost", 0))
	if s := screen(m); !strings.Contains(s, "disconnected: connection lost") || !strings.Contains(s, "demo boot") {
		t.Errorf("disconnect lost records or state:\n%s", s)
	}

	send(m, ConnMsg(Connected, "ws://a/ws", 2))
	if s := screen(m); strings.Contains(s, restartedLabel) || !strings.Contains(s, "malformed 2") {
		t.Errorf("same-app reconnect drew a divider or lost the malformed count:\n%s", s)
	}

	relaunched := appBoot()
	relaunched.IsolateID = "isolates/2"
	send(m, RecordMsg(vmservice.Item{Rec: relaunched, Restarted: true}, 2))
	if n := strings.Count(screen(m), restartedLabel); n != 1 {
		t.Errorf("relaunch drew %d dividers, want 1:\n%s", n, screen(m))
	}
}

func TestCapDropsOldestAndKeepsCursorOnItsRecord(t *testing.T) {
	m := newModel(t, numbered("r%d", 0, MaxEntries)...)
	send(m, append(keys("g"), slices.Repeat(keys("down"), 100)...)...)

	for _, r := range numbered("r%d", MaxEntries, 5) {
		send(m, RecordMsg(vmservice.Item{Rec: r}, 0))
	}

	if len(m.entries) != MaxEntries || m.dropped != 5 {
		t.Errorf("entries = %d, dropped = %d; want %d, 5", len(m.entries), m.dropped, MaxEntries)
	}
	if r, ok := m.current(); !ok || r.entry.Rec.Message != "r100" {
		t.Errorf("cursor moved off r100 to %+v", r)
	}
	if s := screen(m); !strings.Contains(s, "dropped 5") {
		t.Errorf("status lacks the dropped count:\n%s", s)
	}
}

func TestCapDropNeverLeavesALeadingDivider(t *testing.T) {
	m := newModel(t, appBoot())
	send(m, RecordMsg(vmservice.Item{Rec: appBoot(), Restarted: true}, 0))
	recs := numbered("r%d", 0, MaxEntries-2)
	for _, r := range recs[:len(recs)-1] {
		send(m, RecordMsg(vmservice.Item{Rec: r}, 0))
	}
	send(m, keys("g", "down", "down", "down", "down")...)         // headers: appBoot, appBoot, r0, r1, r2
	send(m, RecordMsg(vmservice.Item{Rec: recs[len(recs)-1]}, 0)) // drops the first record

	if m.rows[0].kind == rowDivider {
		t.Error("dropping the oldest record left the divider as the first row")
	}
	if r, _ := m.current(); r.entry.Rec.Message != "r2" {
		t.Errorf("cursor moved off r2 to %q", r.entry.Rec.Message)
	}
}

func TestNewerSchemaWarnsOnce(t *testing.T) {
	r := appBoot()
	r.V = 2
	m := newModel(t, r, r)

	if s := screen(m); strings.Count(s, "schema v2") != 1 {
		t.Errorf("want one schema warning:\n%s", s)
	}
}

func TestResizeClampsCursorAndPinsBottomStatusBar(t *testing.T) {
	m := newModel(t, appBoot(), network(), stateTrace())
	send(m, tea.WindowSizeMsg{Width: 40, Height: 6})

	if m.cursor < m.offset || m.cursor >= m.offset+m.bodyHeight() {
		t.Errorf("cursor %d outside view [%d, %d)", m.cursor, m.offset, m.offset+m.bodyHeight())
	}
	lines := strings.Split(screen(m), "\n")
	if len(lines) != 6 {
		t.Errorf("lines = %d, want 6", len(lines))
	}
	for _, line := range lines {
		if w := ansi.StringWidth(line); w > 40 {
			t.Errorf("line %q is %d cells, want ≤ 40", line, w)
		}
	}
}

func TestWaitingStateBeforeAnyRecord(t *testing.T) {
	m := newModel(t)
	if s := screen(m); !strings.Contains(s, "waiting for ./.flutter.vmservice") {
		t.Errorf("no waiting state:\n%s", s)
	}
}

func FuzzViewSafetyAndGeometry(f *testing.F) {
	f.Add("hello\x1b]52;c;pwn\x07", "App\x9b2J", `{"k\x1b[31m":"v\nline2"}`, "err\r\nbad", 60, 12, true)
	f.Add("plain", "Network", `[1,2,3]`, "", 25, 4, false)
	f.Add("tree", "App", `{"k\u001b]52;c;x\u0007":"v\u009b2J","a":[1,{"b\u2028":"x\ny"}]}`, "", 40, 10, true)
	f.Fuzz(func(t *testing.T, msg, layer, rawData, errStr string, w, h int, wrap bool) {
		w = 10 + ((w%200)+200)%200
		h = 3 + ((h%60)+60)%60
		m := NewWithOptions(Options{Target: "target\x1b[2J"})
		send(m, tea.WindowSizeMsg{Width: w, Height: h})
		r := appBoot()
		r.Message = msg
		r.Layer = layer
		r.Error = errStr
		r.Stack = "frame1\x1b[31m\nframe2\x9b2J"
		if len(rawData) > 0 {
			r.Data = json.RawMessage(rawData)
		}
		send(m, RecordMsg(vmservice.Item{Rec: r}, 0))
		send(m, key("enter"))
		if wrap {
			send(m, key("w"))
		}
		plain := screen(m)
		lines := strings.Split(plain, "\n")
		if len(lines) != h {
			t.Fatalf("rendered %d lines, want %d", len(lines), h)
		}
		for i, line := range lines {
			if cw := ansi.StringWidth(line); cw > w {
				t.Fatalf("line %d width = %d, want ≤ %d: %q", i, cw, w, line)
			}
			if strings.ContainsFunc(line, controlRune) {
				t.Fatalf("line %d leaked a control rune in %q", i, line)
			}
		}
	})
}

func TestWrapJumpToEndScrollsInBoundedTime(t *testing.T) {
	const n = 3000
	m := sizedModel(t, 40, 20, numbered("record %d with a message long enough to wrap twice at forty", 0, n)...)
	send(m, keys("w", "g")...)

	start := time.Now()
	send(m, key("G"))
	// Settling under wrap must cost O(screen), not O(rows²): the quadratic
	// walk took ~20 s here.
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("G under wrap took %v over %d rows", d, n)
	}
	if m.cursor != len(m.rows)-1 || !strings.Contains(screen(m), fmt.Sprintf("%d with a message", n-1)) {
		t.Errorf("last record not on screen after G under wrap:\n%s", screen(m))
	}
	span := 0
	for i := m.offset; i <= m.cursor; i++ {
		span += len(m.wrappedLines(i))
	}
	if span > m.bodyHeight() || (m.offset > 0 && span+len(m.wrappedLines(m.offset-1)) <= m.bodyHeight()) {
		t.Errorf("rows %d..%d span %d lines; body holds %d and must be filled", m.offset, m.cursor, span, m.bodyHeight())
	}
}

func TestPasteIntoFilterAppliesQuery(t *testing.T) {
	m := newModel(t, appBoot(), network(), stateTrace())

	send(m, key("/"), tea.PasteMsg{Content: "Jane"}, key("enter"))

	if m.query != "jane" || len(m.rows) != 1 {
		t.Errorf("after pasting Jane: query = %q, rows = %d; want %q, 1", m.query, len(m.rows), "jane")
	}
	if s := screen(m); !strings.Contains(s, "/jane") {
		t.Errorf("status bar lacks the pasted query:\n%s", s)
	}
}

func TestReopenedFilterKeepsFollowUntilQueryChanges(t *testing.T) {
	m := newModel(t, appBoot(), network(), stateTrace())
	send(m, filterBy("Jane")...)
	send(m, keys("G")...)
	if !m.follow {
		t.Fatal("G did not restore follow")
	}

	send(m, key("/"), key("left"), cursor.BlinkMsg{})

	if !m.follow || m.query != "jane" {
		t.Errorf("follow = %v, query = %q after reopening the filter without editing; want true, %q", m.follow, m.query, "jane")
	}
}

func TestWheelScrollsWrappedRows(t *testing.T) {
	const n = 200
	m := sizedModel(t, 40, 21, numbered("record %d with a message long enough to wrap twice at forty", 0, n)...)
	send(m, key("w"))

	top := m.offset
	send(m, slices.Repeat([]tea.Msg{wheelUp}, 5)...)
	if m.offset >= top {
		t.Errorf("5 wheel-ups under wrap left offset at %d, want above %d", m.offset, top)
	}

	send(m, append(keys("g"), slices.Repeat([]tea.Msg{wheelDown}, n)...)...)
	if s := screen(m); !strings.Contains(s, fmt.Sprintf("record %d", n-1)) {
		t.Errorf("wheel-down under wrap never reached the last record:\n%s", s)
	}
}

func TestWheelUpKeepsTheCursorOnTheLowestWholeRow(t *testing.T) {
	// Every row wraps to 3 lines, so 7 rows fill the 21-line body exactly.
	m := sizedModel(t, 40, 22, numbered("record %d with a message long enough to wrap twice at forty", 0, 200)...)
	send(m, key("w"), wheelUp)
	span := 0
	for i := m.offset; i <= m.cursor; i++ {
		span += len(m.wrappedLines(i))
	}
	if m.cursor == m.offset || span > m.bodyHeight() || span+len(m.wrappedLines(m.cursor+1)) <= m.bodyHeight() {
		t.Errorf("cursor on row %d of rows %d.. spanning %d lines; want the lowest row whole in the %d-line body:\n%s", m.cursor, m.offset, span, m.bodyHeight(), screen(m))
	}
}

func TestCursorSurvivesRebuildThroughZeroRows(t *testing.T) {
	setup := func(t *testing.T) *Model {
		t.Helper()
		m := newModel(t, numbered("r%d", 0, 50)...)
		send(m, append(keys("g"), slices.Repeat(keys("down"), 30)...)...)
		return m
	}
	for name, steps := range map[string][]tea.Msg{
		"level cycle": slices.Repeat(keys("L"), 9),
		"filter typo": append(append([]tea.Msg{key("/")}, typed("r3zz")...),
			tea.KeyPressMsg{Code: tea.KeyBackspace}, tea.KeyPressMsg{Code: tea.KeyBackspace}, key("esc")),
	} {
		t.Run(name, func(t *testing.T) {
			m := setup(t)
			send(m, steps...)
			r, ok := m.current()
			if !ok {
				t.Fatal("no cursor row after passing through zero rows")
			}
			if got := r.entry.Rec.Message; got != "r30" {
				t.Errorf("cursor on %q after passing through zero rows, want r30", got)
			}
		})
	}
}

func TestCursorStaysOnItsLineInsideMultiLineBlocksAcrossRebuilds(t *testing.T) {
	r := appBoot()
	r.Message = "m1\nm2\nm3"
	r.Data = json.RawMessage(`{"sql":"s1\ns2\ns3"}`)
	r.Error = "e1\ne2\ne3"
	r.Stack = "f1\nf2\nf3\nf4\nf5"
	for _, line := range []string{"m3", "s3", "e3", "f4"} {
		for name, trigger := range map[string]tea.Msg{
			"level":   key("L"),
			"restart": RecordMsg(vmservice.Item{Rec: appBoot(), Restarted: true}, 0),
		} {
			t.Run(line+"/"+name, func(t *testing.T) {
				m := newModel(t, r)
				send(m, keys("enter", "g")...)
				stepInside(t, m)
				for range len(m.rows) {
					if m.rows[m.cursor].text == line {
						break
					}
					send(m, key("down"))
				}
				if m.rows[m.cursor].text != line {
					t.Fatalf("no row %q", line)
				}
				send(m, trigger)
				if got := m.rows[m.cursor].text; got != line {
					t.Errorf("cursor moved from %q to %q", line, got)
				}
			})
		}
	}
}

func TestRestartDividerSurvivesFilteredFirstRecord(t *testing.T) {
	m := newModel(t, appBoot())
	send(m, keys("L", "L")...) // ≥info hides stateTrace
	after := appBoot()
	after.Message = "after restart"

	send(m, RecordMsg(vmservice.Item{Rec: stateTrace(), Restarted: true}, 0))
	send(m, RecordMsg(vmservice.Item{Rec: after}, 0))

	s := screen(m)
	if strings.Count(s, "── "+restartedLabel) != 1 || strings.Index(s, restartedLabel) > strings.Index(s, "after restart") || m.records != 3 {
		t.Errorf("want one divider above the first shown record after the restart, 3 records (got %d):\n%s", m.records, s)
	}
}

func TestCtrlCQuitsInEveryMode(t *testing.T) {
	ctrlC := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	for name, open := range map[string][]tea.Msg{
		"normal": nil,
		"filter": keys("/"),
		"layer":  keys("f"),
	} {
		t.Run(name, func(t *testing.T) {
			m := newModel(t, appBoot())
			send(m, open...)
			cmd := send(m, ctrlC)
			if cmd == nil {
				t.Fatal("ctrl+c returned no command, want tea.Quit")
			}
			if _, quit := cmd().(tea.QuitMsg); !quit {
				t.Error("ctrl+c did not quit")
			}
		})
	}
}

const tallW, tallH = 80, 24

// tallModel is the 80x24 reproduction: a record whose data holds a
// 4,000-character single-line string, expanded and wrapped, then a short
// record below it, with the cursor on the first header.
func tallModel(t *testing.T) *Model {
	t.Helper()
	return tallModelThen(t, stateTrace())
}

func tallModelThen(t *testing.T, after ...record.Record) *Model {
	t.Helper()
	blob := "THE-START" + strings.Repeat("x", 4000-len("THE-START")-len("THE-END")) + "THE-END"
	r := appBoot()
	r.Data = json.RawMessage(fmt.Sprintf(`{"blob":%q}`, blob))
	m := sizedModel(t, tallW, tallH, append([]record.Record{r}, after...)...)
	send(m, keys("g", "enter", "w")...)
	return m
}

// shows reports whether s is on screen, allowing it to wrap across lines.
func shows(m *Model, s string) bool {
	return strings.Contains(strings.ReplaceAll(screen(m), "\n", ""), s)
}

func onBlob(m *Model) bool {
	r, ok := m.current()
	return ok && r.node != nil && r.node.Key == "blob"
}

func pressUntil(m *Model, msg tea.Msg, s string) bool {
	for range 1000 {
		if shows(m, s) {
			return true
		}
		send(m, msg)
	}
	return shows(m, s)
}

var (
	wheelDown = tea.MouseWheelMsg{Button: tea.MouseWheelDown}
	wheelUp   = tea.MouseWheelMsg{Button: tea.MouseWheelUp}
)

func TestWrapScrollsThroughRowTallerThanBody(t *testing.T) {
	for name, tc := range map[string]struct{ down, up tea.Msg }{
		"keys":  {key("down"), key("up")},
		"vim":   {key("j"), key("k")},
		"wheel": {wheelDown, wheelUp},
	} {
		t.Run(name, func(t *testing.T) {
			m := tallModel(t)
			if !pressUntil(m, tc.down, "THE-END") {
				t.Fatalf("THE-END never shown by moving down:\n%s", screen(m))
			}
			if !onBlob(m) {
				t.Fatalf("THE-END shown with the cursor off the blob row:\n%s", screen(m))
			}
			send(m, tc.down)
			if r, _ := m.current(); r.kind != rowHeader || r.entry.Rec.Layer != "State" {
				t.Fatalf("down past the blob's end landed on %+v, want the next record:\n%s", r, screen(m))
			}
			if !pressUntil(m, tc.up, "THE-START") {
				t.Fatalf("THE-START never shown by moving back up:\n%s", screen(m))
			}
			if first, _, _ := strings.Cut(screen(m), "\n"); !onBlob(m) || !strings.HasPrefix(first, "❯") || !strings.Contains(first, `blob: "THE-`) {
				t.Errorf("back at the blob's top, first line = %q, want the blob row's first line:\n%s", first, screen(m))
			}
		})
	}
}

func TestWrapTallRowShowsTheRightScreenful(t *testing.T) {
	long := appBoot()
	long.Message = "MSG-START " + strings.Repeat("word ", 800) + "MSG-END"
	for name, tc := range map[string]struct {
		after      []record.Record
		msgs       []tea.Msg
		onBlob     bool
		want, hide string
	}{
		"from below by key":       {[]record.Record{stateTrace()}, keys("G", "up"), true, "THE-END", "THE-START"},
		"from below by wheel":     {[]record.Record{stateTrace()}, []tea.Msg{key("G"), wheelUp}, true, "THE-END", "THE-START"},
		"from above after an up":  {[]record.Record{stateTrace()}, keys("G", "up", "g", "down"), true, "THE-START", ""}, // one down: the header steps straight onto the tall blob
		"following, jump to end":  {nil, keys("G"), false, "THE-END", "THE-START"},
		"following, record lands": {[]record.Record{stateTrace()}, []tea.Msg{key("G"), RecordMsg(vmservice.Item{Rec: long}, 0)}, false, "MSG-END", "MSG-START"},
	} {
		t.Run(name, func(t *testing.T) {
			m := tallModelThen(t, tc.after...)
			send(m, tc.msgs...)
			if (tc.onBlob && !onBlob(m)) || !shows(m, tc.want) || (tc.hide != "" && shows(m, tc.hide)) {
				t.Errorf("want %q shown and %q hidden (cursor on blob: %v):\n%s", tc.want, tc.hide, tc.onBlob, screen(m))
			}
		})
	}
}

var linePos = regexp.MustCompile(`line (\d+)-(\d+)/(\d+)`)

func TestWrapStatusShowsLinePositionInsideTallRow(t *testing.T) {
	for name, tc := range map[string]struct {
		width, downs, first int
		end                 bool
		then                []tea.Msg
	}{
		// From the header, the first down steps onto the tall blob.
		"caller row":         {width: tallW, then: keys("esc", "right", "up")},
		"blob top":           {width: tallW, downs: 1, first: 1},
		"one line down":      {width: tallW, downs: 2, first: 2},
		"blob end":           {width: tallW, end: true},
		"narrow":             {width: 30, downs: 1, first: 1},
		"wheel down":         {width: tallW, downs: 1, then: []tea.Msg{wheelDown}, first: 1 + wheelStep},
		"wheel down then up": {width: tallW, downs: 1, then: []tea.Msg{wheelDown, wheelDown, wheelUp}, first: 1 + wheelStep},
	} {
		t.Run(name, func(t *testing.T) {
			m := tallModel(t)
			send(m, tea.WindowSizeMsg{Width: tc.width, Height: tallH})
			send(m, slices.Repeat(keys("down"), tc.downs)...)
			if tc.end {
				pressUntil(m, key("down"), "THE-END")
			}
			send(m, tc.then...)
			lines := strings.Split(screen(m), "\n")
			status := lines[len(lines)-1]
			got := linePos.FindStringSubmatch(status)
			if tc.first == 0 && !tc.end {
				if got != nil {
					t.Errorf("status %q shows a line position on a row that fits", status)
				}
				return
			}
			if got == nil {
				t.Fatalf("status %q lacks the line position", status)
			}
			a, _ := strconv.Atoi(got[1])
			b, _ := strconv.Atoi(got[2])
			n, _ := strconv.Atoi(got[3])
			if body := tallH - 1; b-a+1 != body || b > n {
				t.Errorf("status %q: want a %d-line window inside the row", status, body)
			}
			if tc.end && b != n {
				t.Errorf("status %q at THE-END, want the window to end at the last line", status)
			}
			if !tc.end && a != tc.first {
				t.Errorf("status %q, want the window to start at line %d", status, tc.first)
			}
		})
	}
}

func TestWrapTallRowStaysReadableAfterResizeAndWrapToggle(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		msgs []tea.Msg
		want []string
	}{
		"taller":      {msgs: []tea.Msg{tea.WindowSizeMsg{Width: tallW, Height: 80}}, want: []string{"THE-START", "THE-END"}},
		"wider":       {msgs: []tea.Msg{tea.WindowSizeMsg{Width: 160, Height: tallH}}, want: []string{"THE-END"}},
		"shorter":     {msgs: []tea.Msg{tea.WindowSizeMsg{Width: tallW, Height: 8}}},
		"narrower":    {msgs: []tea.Msg{tea.WindowSizeMsg{Width: 30, Height: tallH}}},
		"tiny":        {msgs: []tea.Msg{tea.WindowSizeMsg{Width: 10, Height: 4}}},
		"help bar":    {msgs: keys("?")},
		"wrap off":    {msgs: keys("w"), want: []string{"THE-"}},
		"wrap toggle": {msgs: keys("w", "w"), want: []string{"THE-START"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := tallModel(t)
			pressUntil(m, key("down"), "THE-END")
			send(m, tc.msgs...)
			for _, s := range tc.want {
				if !shows(m, s) {
					t.Errorf("%s not shown right after the change:\n%s", s, screen(m))
				}
			}
			if got, want := len(strings.Split(screen(m), "\n")), m.height; got != want {
				t.Errorf("screen has %d lines, want %d", got, want)
			}
			if !onBlob(m) {
				t.Fatalf("cursor left the blob row:\n%s", screen(m))
			}
			if !pressUntil(m, key("up"), `blob: "THE-`) || !onBlob(m) {
				t.Errorf("up did not lead back to the blob's first line:\n%s", screen(m))
			}
			if m.wrap && (!pressUntil(m, key("down"), "THE-END") || !onBlob(m)) {
				t.Errorf("down did not lead to the blob's last line:\n%s", screen(m))
			}
		})
	}
}

var token = regexp.MustCompile(`\b[hdz]\d{3}\b`)

func tokens(prefix string, n int) string {
	return strings.Join(lo.Times(n, func(i int) string { return fmt.Sprintf("%s%03d", prefix, i) }), " ")
}

func TestWrapEveryLineReachableByDownAloneAndUpAlone(t *testing.T) {
	short := appBoot()
	tallHead := appBoot()
	tallHead.Message = "head " + tokens("h", 120)
	tallData := network()
	tallData.Data = json.RawMessage(fmt.Sprintf(`{"blob":%q,"n":1}`, tokens("d", 150)))
	last := stateTrace()
	last.Message = "last " + tokens("z", 100)
	m := sizedModel(t, 40, 12, short, tallHead, tallData, short, last)
	send(m, keys("g", "tab", "enter", "w", "g")...)
	want := token.FindAllString(tokens("h", 120)+" "+tokens("d", 150)+" "+tokens("z", 100), -1)

	// Down runs first in each pair so up starts from the bottom it reached.
	for _, pair := range [][2]string{
		{"down", "up"},
		{"pgdown", "pgup"},
	} {
		send(m, key("g"))
		for _, name := range pair {
			seen := map[string]bool{}
			for range 400 {
				for _, tok := range token.FindAllString(screen(m), -1) {
					seen[tok] = true
				}
				send(m, key(name))
			}
			var missing []string
			for _, tok := range want {
				if !seen[tok] {
					missing = append(missing, tok)
				}
			}
			if len(missing) > 0 {
				t.Errorf("%s alone never showed %d of %d tokens, first %v", name, len(missing), len(want), missing[0])
			}
		}
	}
}

func TestWrapSingleTallRowScrollsByPage(t *testing.T) {
	rec := appBoot()
	rec.Message = "SOLO-START " + strings.Repeat("word ", 600) + "SOLO-END"
	m := sizedModel(t, tallW, tallH, rec)
	send(m, keys("w", "g")...)
	if !shows(m, "SOLO-START") || shows(m, "SOLO-END") {
		t.Fatalf("initial screen did not start at top of solo tall row:\n%s", screen(m))
	}
	if !pressUntil(m, key("pgdown"), "SOLO-END") {
		t.Fatalf("pgdown never reached SOLO-END on a single tall row:\n%s", screen(m))
	}
	if !pressUntil(m, key("pgup"), "SOLO-START") {
		t.Fatalf("pgup never returned to SOLO-START on a single tall row:\n%s", screen(m))
	}
}

func TestWrapLineOffSurvivesSiblingFoldAboveCursor(t *testing.T) {
	rec := appBoot()
	rec.Data = json.RawMessage(fmt.Sprintf(`{"a":{"nested":1,"extra":2},"z":%q}`, "THE-START "+strings.Repeat("word ", 600)+"THE-END"))
	m := sizedModel(t, tallW, tallH, rec)
	// Open only the record header (leaving "a" folded), move onto tall "z", and scroll inside it.
	send(m, append(keys("g", "right", "w"), slices.Repeat(keys("down"), 7)...)...)
	wantLineOff := m.lineOff
	if wantLineOff == 0 {
		t.Fatalf("setup did not advance lineOff inside z:\n%s", screen(m))
	}
	// Pressing "E" expands folded sibling "a" above "z", changing z.parent without leaving z.
	send(m, key("E"))
	if m.lineOff != wantLineOff {
		t.Errorf("expanding sibling above cursor reset lineOff from %d to %d", wantLineOff, m.lineOff)
	}
}

func steppedUp(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "up", "k", "pgup":
			return true
		}
	case tea.MouseWheelMsg:
		return msg.Button == tea.MouseWheelUp
	}
	return false
}

// steppedIn reports whether msg may move the cursor into a record: Tab and
// Shift+Tab jump to expandable rows, → steps in at full depth.
func steppedIn(msg tea.Msg) bool {
	k, ok := msg.(tea.KeyPressMsg)
	return ok && slices.Contains([]string{"tab", "shift+tab", "right", "l"}, k.String())
}

func walkRecord(t *rapid.T, seq int64) tea.Msg {
	r := appBoot()
	r.Seq = seq
	r.Layer = rapid.SampledFrom([]string{"App", "Network", "State"}).Draw(t, "layer")
	lvl := rapid.SampledFrom(record.Levels).Draw(t, "level")
	r.Level, r.Severity = lvl.Name, lvl.Severity
	r.Message = fmt.Sprintf("m%d %s", seq, strings.Repeat("word ", rapid.IntRange(0, 300).Draw(t, "words")))
	switch rapid.SampledFrom([]string{"plain", "data", "error"}).Draw(t, "shape") {
	case "data":
		blob := strings.Repeat("x", rapid.IntRange(0, 5000).Draw(t, "blob"))
		r.Data = json.RawMessage(fmt.Sprintf(`{"blob":%q,"list":[1,2,{"k":"a\nb\nc"}]}`, blob))
	case "error":
		r.Error = strings.Repeat("err ", rapid.IntRange(0, 400).Draw(t, "error"))
		r.Stack = "f1\nf2\n" + strings.Repeat("frame ", rapid.IntRange(0, 300).Draw(t, "frames"))
	}
	return RecordMsg(vmservice.Item{Rec: r, Restarted: rapid.IntRange(0, 19).Draw(t, "restart") == 0}, 0)
}

func TestWrapWalkKeepsBodyAndLineOffsetInBounds(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		m := NewWithOptions(Options{Target: "./.flutter.vmservice"})
		send(m, tea.WindowSizeMsg{Width: tallW, Height: tallH}, key("w"), key("enter"))
		var seq int64
		do := func(msgs ...tea.Msg) {
			for _, msg := range msgs {
				before, _ := m.cursorID()
				send(m, msg)
				checkWalkStep(t, m, before, msg)
			}
		}
		record := func(t *rapid.T) {
			seq++
			do(walkRecord(t, seq))
		}
		for range 3 {
			record(t)
		}
		t.Repeat(map[string]func(*rapid.T){
			"record": record,
			"step": func(t *rapid.T) {
				do(key(rapid.SampledFrom([]string{"up", "down", "j", "k"}).Draw(t, "key")))
			},
			"wheel": func(t *rapid.T) {
				do(rapid.SampledFrom([]tea.Msg{wheelDown, wheelUp}).Draw(t, "wheel"))
			},
			"resize": func(t *rapid.T) {
				do(tea.WindowSizeMsg{Width: rapid.IntRange(1, 140).Draw(t, "width"), Height: rapid.IntRange(1, 50).Draw(t, "height")})
			},
			"filter": func(t *rapid.T) {
				do(key("/"))
				do(typed(rapid.SampledFrom([]string{"m1", "word", "x", "zz"}).Draw(t, "query"))...)
				do(key(rapid.SampledFrom([]string{"enter", "esc"}).Draw(t, "end")))
			},
			"key": func(t *rapid.T) {
				do(key(rapid.SampledFrom([]string{
					"pgup", "pgdown", "g", "G", "enter", "space", "right", "left",
					"l", "h", "E", "w", "esc", "tab", "shift+tab", "n", "N", "f", "1", "?", "L", "F", "c", "v", "y", "Y",
				}).Draw(t, "key")))
			},
		})
	})
}

func checkWalkStep(t *rapid.T, m *Model, before rowID, msg tea.Msg) {
	bars := 0
	for _, on := range []bool{m.layering, m.filtering, m.showHelp} {
		if on {
			bars++
		}
	}
	if got, want := len(strings.Split(m.View().Content, "\n")), m.bodyHeight()+bars+1; got != want {
		t.Fatalf("%T %v: view has %d lines, want body %d + %d bars + status", msg, msg, got, m.bodyHeight(), bars)
	}
	hi := 0
	if m.wrap && len(m.rows) > 0 {
		hi = max(len(m.wrappedLines(m.cursor))-m.bodyHeight(), 0)
	}
	if m.lineOff < 0 || m.lineOff > hi || (m.lineOff > 0 && m.offset != m.cursor) {
		t.Fatalf("%T %v: lineOff %d outside [0, %d] or offset %d != cursor %d", msg, msg, m.lineOff, hi, m.offset, m.cursor)
	}
	if m.offset > m.cursor && linePos.MatchString(m.statusText()) {
		t.Fatalf("%T %v: status shows line position while cursor %d is above offset %d", msg, msg, m.cursor, m.offset)
	}
	if _, ok := m.entryIdx[m.selAnchor]; m.selAnchor != nil && (!ok || len(m.selection()) == 0) {
		t.Fatalf("%T %v: selection anchored on a dropped record or holding none", msg, msg)
	}
	after, _ := m.cursorID()
	if len(m.rows) > 0 && m.onHeader() && m.offset > m.recordEnd(m.cursor) {
		t.Fatalf("%T %v: header %d with its record ending at %d above viewport top %d", msg, msg, m.cursor, m.recordEnd(m.cursor), m.offset)
	}
	stayedIn := before.entry != nil && before.kind != rowHeader && before.kind != rowDivider && before.entry == m.insideEntry()
	if m.insideEntry() != nil && !stayedIn && !steppedIn(msg) && !m.tall(m.cursor) {
		t.Fatalf("%T %v: cursor rests inside a record it never entered (row kind %d)", msg, msg, m.rows[m.cursor].kind)
	}
	switch {
	// A header scrolled above the screen (its open record's body showing) has
	// no screenful to keep.
	case m.follow && m.offset == m.cursor && m.lineOff != hi:
		t.Fatalf("%T %v: following at lineOff %d, want the last screenful %d", msg, msg, m.lineOff, hi)
	case !m.follow && after != before && m.lineOff != 0 && !steppedUp(msg):
		t.Fatalf("%T %v: moved to another row at lineOff %d, want its first line", msg, msg, m.lineOff)
	}
}

func TestWrapTallCursorDoesNotStallIncomingRecords(t *testing.T) {
	huge := appBoot()
	huge.Message = strings.Repeat("segment-with-delimiters/a?b=1&c=2 ", 3000) // ~102 KB
	m := sizedModel(t, tallW, tallH, huge)
	send(m, keys("w", "g", "down")...)
	_ = m.View()

	start := time.Now()
	for i := range 200 {
		r := stateTrace()
		r.Seq = int64(i + 2)
		send(m, RecordMsg(vmservice.Item{Rec: r}, 0))
		_ = m.View()
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("200 incoming records + views with 100 KB cursor row took %v", d)
	}
}

func TestWrapWheelNeverSkipsRowsBesideTallRow(t *testing.T) {
	const after = 30
	m := tallModelThen(t, numbered("after %02d", 1, after)...)

	if !pressUntil(m, wheelDown, "THE-END") {
		t.Fatalf("wheel never reached THE-END:\n%s", screen(m))
	}
	send(m, wheelDown)
	if r, _ := m.current(); r.entry.Rec.Message != "after 01" || !shows(m, "after 01") {
		t.Errorf("wheel past the blob's end landed on %q, want after 01:\n%s", r.entry.Rec.Message, screen(m))
	}

	send(m, key("G"))
	seen := map[string]bool{}
	for range 1000 {
		if shows(m, "THE-END") {
			break
		}
		for i := range after {
			if s := fmt.Sprintf("after %02d", i+1); shows(m, s) {
				seen[s] = true
			}
		}
		send(m, wheelUp)
	}
	for i := range after {
		if s := fmt.Sprintf("after %02d", i+1); !seen[s] {
			t.Errorf("wheel up from the bottom reached THE-END without ever showing %s", s)
		}
	}
}

type cell struct{ s, fg string }

// cells replays a view the way Bubble Tea's renderer does, carrying SGR state
// across newlines, and returns each printed grapheme with its foreground.
func cells(view string) [][]cell {
	lines := [][]cell{nil}
	fg := ""
	var state byte
	for view != "" {
		seq, width, n, next := ansi.DecodeSequence(view, state, nil)
		state, view = next, view[n:]
		switch {
		case seq == "\n":
			lines = append(lines, nil)
		case width > 0:
			lines[len(lines)-1] = append(lines[len(lines)-1], cell{seq, fg})
		case ansi.HasCsiPrefix(seq) && strings.HasSuffix(seq, "m"):
			fg = sgrForeground(fg, strings.Split(seq[2:len(seq)-1], ";"))
		}
	}
	return lines
}

func sgrForeground(fg string, ps []string) string {
	for i := 0; i < len(ps); i++ {
		switch p := ps[i]; p {
		case "", "0", "39":
			fg = ""
		case "38", "48":
			n := 2
			if i+1 < len(ps) && ps[i+1] == "2" {
				n = 4
			}
			if p == "38" {
				fg = strings.Join(ps[i+1:min(i+1+n, len(ps))], ";")
			}
			i += n
		default:
			if v, err := strconv.Atoi(p); err == nil && (v >= 30 && v <= 37 || v >= 90 && v <= 97) {
				fg = p
			}
		}
	}
	return fg
}

func TestWrapScrolledTallRowKeepsItsColours(t *testing.T) {
	blob := "Q-" + strings.Repeat("Q", 3998)
	withData := appBoot()
	withData.Data = json.RawMessage(fmt.Sprintf(`{"blob":%q}`, blob))
	withError := appBoot()
	withError.Error = blob
	for name, tc := range map[string]struct {
		rec   record.Record
		style string
	}{
		"string": {withData, neutralTheme.str.Render("Q")},
		"error":  {withError, neutralTheme.err.Render("Q")},
	} {
		t.Run(name, func(t *testing.T) {
			want := cells(tc.style)[0][0].fg
			m := sizedModel(t, tallW, tallH, tc.rec)
			send(m, keys("g", "enter", "w")...)
			for range 10 {
				if linePos.MatchString(screen(m)) {
					break
				}
				send(m, key("down"))
			}
			send(m, key("down"))
			if got := linePos.FindString(screen(m)); got != "line 2-24/"+strconv.Itoa(m.maxLineOff()+m.bodyHeight()) {
				t.Fatalf("status shows %q, want one line into the tall row:\n%s", got, screen(m))
			}
			lines := cells(m.View().Content)
			painted := 0
			for y, line := range lines[:m.bodyHeight()] {
				for x, c := range line {
					if c.s == "Q" && c.fg != want {
						t.Fatalf("body cell %d,%d drawn in %q, want %q", y, x, c.fg, want)
					}
					if c.s == "Q" {
						painted++
					}
				}
			}
			if painted < m.bodyHeight()*tallW/2 {
				t.Errorf("only %d cells of the tall row on screen", painted)
			}
			for x, c := range lines[len(lines)-1] {
				if c.fg != "" {
					t.Fatalf("status bar cell %d drawn in %q, want the default foreground", x, c.fg)
				}
			}
		})
	}
}

func TestWrapJumpOntoAnotherTallRowOpensAtItsFirstLine(t *testing.T) {
	second := appBoot()
	second.Message = "SECOND-HEAD " + strings.Repeat("y", 4000)
	second.Data = json.RawMessage(`{"n":1}`)
	m := tallModelThen(t, second)
	send(m, append(slices.Repeat(keys("down"), 12), key("tab"))...)
	if r, _ := m.current(); r.kind != rowHeader || !shows(m, "SECOND-HEAD") {
		t.Errorf("tab from inside the blob landed on %+v without its first line:\n%s", r, screen(m))
	}
}

func TestWrapOpenRecordWithTallHeaderScrollsPastBody(t *testing.T) {
	rec := appBoot()
	rec.Message = "HEAD-START " + strings.Repeat("word ", 200) + "HEAD-END"
	rec.Data = json.RawMessage(`{"a":1,"b":2}`)
	recs := append([]record.Record{rec, stateTrace()}, numbered("after %02d", 1, 12)...)
	for name, step := range map[string]tea.Msg{
		"down":   key("down"),
		"pgdown": key("pgdown"),
		"wheel":  wheelDown,
	} {
		t.Run(name, func(t *testing.T) {
			m := sizedModel(t, 40, 10, recs...)
			send(m, keys("g", "enter", "w")...)
			pastHeader := false
			reachedNext := false
			for range 200 {
				send(m, step)
				if m.offset > m.cursor {
					pastHeader = true
					if linePos.MatchString(m.statusText()) {
						t.Fatalf("status %q shows line position with header off screen (cursor %d, offset %d)", m.statusText(), m.cursor, m.offset)
					}
				}
				if cur, ok := m.current(); ok && cur.entry != m.entries[0] {
					reachedNext = true
					break
				}
			}
			if !pastHeader {
				t.Fatal("never scrolled past tall header into its body")
			}
			if !reachedNext {
				t.Fatalf("wedged inside tall-header record (cursor %d, offset %d, lineOff %d)", m.cursor, m.offset, m.lineOff)
			}
		})
	}
	t.Run("wheel up onto tall header", func(t *testing.T) {
		m := sizedModel(t, 40, 10, recs...)
		send(m, keys("g", "enter", "w")...)
		for m.offset == 0 {
			send(m, key("down"))
		}
		if m.cursor != 0 || m.offset != 1 {
			t.Fatalf("setup cursor=%d, offset=%d, want 0, 1", m.cursor, m.offset)
		}
		send(m, wheelUp)
		if !shows(m, "HEAD-END") || shows(m, "HEAD-START") {
			t.Fatalf("wheel up onto tall header did not land at its last screenful:\n%s", screen(m))
		}
	})
}

func TestUnwrappedFollowDoesNotParseHiddenPreviews(t *testing.T) {
	recs := networks(50)
	m := sizedModel(t, 120, 10, recs...)
	if m.entries[0].Tree != nil || m.entries[0].previewDone {
		t.Fatal("hidden entry was parsed and rendered during unwrapped follow")
	}
}

func TestToggleAllCollapseUnderFollowAndWrapFillsBody(t *testing.T) {
	recs := networks(30)
	m := sizedModel(t, 120, 20, recs...)
	send(m, keys("w", "E", "E")...)
	if !m.follow || m.cursor != 29 || m.offset != 29-(m.bodyHeight()-1) {
		t.Fatalf("follow=%v, cursor=%d, offset=%d; want true, 29, %d", m.follow, m.cursor, m.offset, 29-(m.bodyHeight()-1))
	}
}

func TestToggleAllDoesNotParseFilteredOutRecords(t *testing.T) {
	m := newModel(t, stateTrace(), network())
	send(m, keys("L", "L", "E")...) // ≥info hides stateTrace
	send(m, RecordMsg(vmservice.Item{Rec: stateTrace()}, 0))
	if m.entries[0].Tree != nil || m.entries[2].Tree != nil {
		t.Fatal("toggleAll / addEntry parsed JSON for filtered-out records")
	}
	if m.entries[1].Tree == nil {
		t.Fatal("visible record was not expanded")
	}
	send(m, slices.Repeat(keys("L"), 7)...) // cycle back to ≥trace
	if !strings.Contains(screen(m), "items") {
		t.Fatalf("deferred expand did not materialize once filter revealed record:\n%s", screen(m))
	}
}

func TestToggleAllCollapseDoesNotParseFilteredOutRecords(t *testing.T) {
	hidden := stateTrace()
	hidden.Stack = "#0 main (app.dart:1)\n#1 run (app.dart:2)"
	m := newModel(t, hidden, network())
	send(m, keys("L", "L", "E")...) // ≥info hides stateTrace
	send(m, RecordMsg(vmservice.Item{Rec: hidden}, 0))
	send(m, key("E"))
	if m.openAll {
		t.Fatal("second E did not collapse")
	}
	for _, i := range []int{0, 2} {
		if e := m.entries[i]; e.Tree != nil || e.stack != nil {
			t.Fatalf("collapse parsed filtered-out entry %d: Tree=%v stack=%v", i, e.Tree != nil, e.stack != nil)
		}
	}
}

// controlRune is the test's own oracle for terminal-unsafe runes, independent
// of termsafe.IsControl: C0, DEL, C1 and the U+2028/U+2029 line breaks.
func controlRune(r rune) bool {
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == '\u2028' || r == '\u2029'
}

func TestHelpBarListsEveryBoundKey(t *testing.T) {
	t.Parallel()
	m := sizedModel(t, 250, 20, appBoot())
	send(m, key("?"))
	for _, s := range []string{"Tab/S-Tab next", "PgUp/PgDn page", "y/Y copy", "v select", "f/F layer", "End follow", "Home top", "? help"} {
		if !shows(m, s) {
			t.Errorf("help bar lacks %q:\n%s", s, screen(m))
		}
	}
}

// clip is the clipboard text cmd sets, or "" for none.
func clip(cmd tea.Cmd) string {
	if cmd == nil {
		return ""
	}
	return fmt.Sprint(cmd())
}

// checkCopiedJSON fails unless cmd copies recs' JSON, one record per line.
func checkCopiedJSON(t *testing.T, cmd tea.Cmd, recs ...record.Record) {
	t.Helper()
	want := strings.Join(lo.Map(recs, func(r record.Record, _ int) string { return string(r.JSON()) }), "\n")
	if got := clip(cmd); got != want {
		t.Errorf("copied\n%q\nwant\n%q", got, want)
	}
}

func TestRangeSelectCopiesEveryRecordBetweenAnchorAndCursor(t *testing.T) {
	t.Parallel()
	recs := numbered("rec %d", 0, 4)
	for name, tc := range map[string]struct {
		keys   []string
		want   []record.Record
		notice string
	}{
		"forward Y is JSON lines": {keys: []string{"g", "v", "down", "down", "Y"}, want: recs[:3], notice: "copied 3 records"},
		"upward keeps time order": {keys: []string{"v", "up", "up", "Y"}, want: recs[1:], notice: "copied 3 records"},
		"anchor alone is one":     {keys: []string{"g", "down", "v", "Y"}, want: recs[1:2], notice: "copied 1 record ·"},
		"End stops at the last":   {keys: []string{"g", "down", "v", "end", "Y"}, want: recs[1:], notice: "copied 3 records"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newModel(t, recs...)
			send(m, keys(tc.keys[:len(tc.keys)-1]...)...)
			checkCopiedJSON(t, send(m, key(tc.keys[len(tc.keys)-1])), tc.want...)
			if !shows(m, tc.notice) {
				t.Errorf("status lacks %q:\n%s", tc.notice, screen(m))
			}
			if m.selAnchor != nil {
				t.Error("selection survived the copy")
			}
		})
	}
}

func TestRangeSelectYDescribesEachRecordSeparatedByABlankLine(t *testing.T) {
	t.Parallel()
	m := newModel(t, appBoot(), network())
	got := clip(send(m, keys("g", "v", "down", "y")...))
	boot, net, ok := strings.Cut(got, "\n\n")
	if !ok || !strings.HasSuffix(boot, "[App] info: demo boot") || strings.Contains(net, "demo boot") ||
		!strings.Contains(net, "[Network] info: ← 200 GET") || !strings.Contains(net, "\ndata: {\n  \"status\": 200,") {
		t.Errorf("copied %q, want the App record, a blank line, then the Network record with its data", got)
	}
}

func TestRangeSelectExtendsByTab(t *testing.T) {
	t.Parallel()
	m := newModel(t, appBoot(), network(), network())
	checkCopiedJSON(t, send(m, keys("g", "v", "tab", "tab", "Y")...), appBoot(), network(), network())
}

func TestRangeSelectEndIgnoresLaterArrivals(t *testing.T) {
	t.Parallel()
	recs := numbered("rec %d", 0, 5)
	m := newModel(t, recs[:3]...)
	send(m, keys("g", "v", "end")...)
	for _, r := range recs[3:] {
		send(m, RecordMsg(vmservice.Item{Rec: r}, 0))
	}
	checkCopiedJSON(t, send(m, key("Y")), recs[:3]...)
}

func TestRangeSelectNoticeAndStatus(t *testing.T) {
	t.Parallel()
	m := newModel(t, numbered("rec %d", 0, 4)...)
	send(m, keys("g", "v", "down", "down")...)
	if !shows(m, "3 selected") {
		t.Errorf("status lacks selection count:\n%s", screen(m))
	}
	marked := lo.Filter(strings.Split(screen(m), "\n"), func(l string, _ int) bool { return strings.HasPrefix(l, selMark+" ") })
	if len(marked) != 2 { // rec 0 and rec 1; rec 2 carries the cursor
		t.Errorf("marked %d rows, want 2:\n%s", len(marked), screen(m))
	}
	send(m, key("y"))
	if !shows(m, "copied 3 records") {
		t.Errorf("status lacks copy notice:\n%s", screen(m))
	}
	if shows(m, "selected") || strings.Contains(screen(m), selMark) {
		t.Errorf("selection still shown after copy:\n%s", screen(m))
	}
}

func TestRangeSelectSkipsHiddenRecordsAndDividers(t *testing.T) {
	t.Parallel()
	recs := numbered("rec %d", 0, 3)
	other := appBoot()
	other.Seq, other.Message = 99, "other"
	m := newModel(t, recs[0], other)
	send(m, RecordMsg(vmservice.Item{Rec: recs[1], Restarted: true}, 0))
	send(m, RecordMsg(vmservice.Item{Rec: recs[2]}, 0))
	send(m, filterBy("rec")...)
	send(m, keys("g", "v", "down", "down")...)
	if !shows(m, "3 selected") {
		t.Errorf("status lacks the visible count:\n%s", screen(m))
	}
	if !slices.ContainsFunc(strings.Split(screen(m), "\n"), func(l string) bool { return strings.HasPrefix(l, "  ── "+restartedLabel) }) {
		t.Errorf("divider inside the selection is marked or missing:\n%s", screen(m))
	}
	checkCopiedJSON(t, send(m, key("Y")), recs...)
}

func TestRangeSelectFromInsideARecordCopiesWholeRecords(t *testing.T) {
	t.Parallel()
	m := newModel(t, appBoot(), network())
	send(m, keys("g", "v", "down", "enter")...)
	stepInside(t, m)
	checkCopiedJSON(t, send(m, key("Y")), appBoot(), network())
}

func TestRangeSelectStopsFollowing(t *testing.T) {
	t.Parallel()
	m := newModel(t, numbered("rec %d", 0, 2)...)
	send(m, key("v"))
	send(m, RecordMsg(vmservice.Item{Rec: numbered("rec %d", 2, 1)[0]}, 0))
	checkCopiedJSON(t, send(m, key("Y")), numbered("rec %d", 1, 1)[0])
}

func TestRangeSelectCancels(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		keys      []string
		wantQuery string
	}{
		"v again":           {keys: []string{"v"}, wantQuery: "rec"},
		"query change":      {keys: []string{"/", "0"}, wantQuery: "rec0"},
		"level change":      {keys: []string{"L"}, wantQuery: "rec"},
		"layer change":      {keys: []string{"f", "a", "enter"}, wantQuery: "rec"},
		"esc keeps filter":  {keys: []string{"esc"}, wantQuery: "rec"},
		"c clears records":  {keys: []string{"c"}, wantQuery: "rec"},
		"second esc filter": {keys: []string{"esc", "esc"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newModel(t, numbered("rec %d", 0, 3)...)
			send(m, filterBy("rec")...)
			send(m, keys("g", "v", "down")...)
			send(m, keys(tc.keys...)...)
			if m.selAnchor != nil {
				t.Fatal("selection still active")
			}
			if m.query != tc.wantQuery {
				t.Errorf("query = %q, want %q", m.query, tc.wantQuery)
			}
		})
	}
}

func TestRangeSelectShrinksWhenItsAnchorIsDropped(t *testing.T) {
	t.Parallel()
	recs := numbered("r%d", 0, MaxEntries+1)
	m := newModel(t, recs[:MaxEntries]...)
	send(m, keys("g", "v", "down", "down")...)
	send(m, RecordMsg(vmservice.Item{Rec: recs[MaxEntries]}, 0))
	checkCopiedJSON(t, send(m, key("Y")), recs[1:3]...)
}

func TestHighlightLayersMatchStyleOverBaseAndKeepsTheRest(t *testing.T) {
	m := newModel(t)
	m.query = "ab"
	base := lipgloss.NewStyle().Foreground(lipgloss.Color("#ff0000"))
	hit := base.Inherit(matchStyle)
	want := base.Render("x") + hit.Render("aB") + base.Render("y") + hit.Render("AB")
	if got := m.highlight("xaByAB", base); got != want {
		t.Errorf("highlight = %q, want %q", got, want)
	}
}

func TestHighlightLeavesTextAloneWhenLowercasingChangesItsLength(t *testing.T) {
	m := newModel(t)
	m.query = "b"
	base := lipgloss.NewStyle().Foreground(lipgloss.Color("#ff0000"))
	// U+0130 (2 bytes) lowercases to a 1-byte "i", so byte offsets into the lowered copy are wrong for the original.
	if got, want := m.highlight("İb", base), base.Render("İb"); got != want {
		t.Errorf("highlight = %q, want unhighlighted %q", got, want)
	}
}

func TestEscInFilterInputClearsTheQuery(t *testing.T) {
	m := newModel(t, numbered("rec %d", 0, 3)...)
	send(m, key("/"))
	send(m, typed("rec 1")...)
	if len(m.rows) != 1 {
		t.Fatalf("setup: rows = %d, want 1", len(m.rows))
	}
	send(m, key("esc"))
	if m.query != "" || m.filtering || m.filter.Value() != "" || len(m.rows) != 3 {
		t.Errorf("query %q, filtering %v, input %q, rows %d; want all cleared and 3 rows", m.query, m.filtering, m.filter.Value(), len(m.rows))
	}
}

func TestNonJSONDataShowsRawAndCopiesItAfterDataLabel(t *testing.T) {
	r := appBoot()
	r.Data = json.RawMessage("{not json")
	m := newModel(t, r)
	send(m, key("enter"))
	if !shows(m, "{not json") {
		t.Errorf("raw data not shown:\n%s", screen(m))
	}
	if got := clip(send(m, key("y"))); !strings.HasSuffix(got, "\ndata: {not json") {
		t.Errorf("copied %q, want it to end with the raw data after \"data: \"", got)
	}
}

func TestLayerBarWithNoLayersSaysSo(t *testing.T) {
	m := newModel(t)
	send(m, key("f"))
	if !shows(m, "layers: none seen yet") {
		t.Errorf("empty layer bar lacks its notice:\n%s", screen(m))
	}
}

func TestLayerBarMarksOnlyFilteredLayersAndNumbersChips(t *testing.T) {
	m := newModel(t, appBoot(), network())
	send(m, key("f"))
	if !shows(m, "1:[ ]") || !shows(m, "2:[ ]") || strings.Contains(screen(m), "✓") {
		t.Errorf("unfiltered bar should number chips with no check:\n%s", screen(m))
	}
	send(m, key("2"))
	if !shows(m, "1:[ ]") || !shows(m, "2:[✓]") {
		t.Errorf("only the toggled layer should be checked:\n%s", screen(m))
	}
}
