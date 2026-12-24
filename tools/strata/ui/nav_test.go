package ui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/samber/lo"

	"github.com/esenmx/stratalog/tools/strata/record"
)

// keyed is a record whose data has n top-level keys k00…, each a nested
// object, so it opens one level per press and grows tall when expanded.
func keyed(seq int64, n int) record.Record {
	r := network()
	r.Seq = seq
	r.Message = fmt.Sprintf("rec %d", seq)
	parts := lo.Times(n, func(i int) string { return fmt.Sprintf(`"k%02d":{"v":%d}`, i, i) })
	r.Data = json.RawMessage("{" + strings.Join(parts, ",") + "}")
	return r
}

func header(t *testing.T, m *Model) string {
	t.Helper()
	r, ok := m.current()
	if !ok || r.kind != rowHeader {
		t.Fatalf("cursor on row kind %d, want a record header", r.kind)
	}
	return r.entry.Rec.Message
}

func TestUpDownMoveBetweenRecordsSkippingOpenBodies(t *testing.T) {
	m := newModel(t, keyed(1, 3), keyed(2, 3), keyed(3, 3))
	send(m, key("E"), key("g"))

	for _, want := range []string{"rec 2", "rec 3", "rec 3"} {
		send(m, key("j"))
		if got := header(t, m); got != want {
			t.Fatalf("j landed on %q, want %q", got, want)
		}
	}
	for _, want := range []string{"rec 2", "rec 1"} {
		send(m, key("k"))
		if got := header(t, m); got != want {
			t.Fatalf("k landed on %q, want %q", got, want)
		}
	}
}

func TestOpeningTheBottomRecordScrollsItIntoView(t *testing.T) {
	for name, tc := range map[string]struct{ key, last, want string }{
		"l":     {"l", "k02", "k00"},
		"enter": {"enter", "k02", "v: 2"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newModel(t, append(numbered("filler %02d", 0, 30), keyed(99, 3))...) // following: rec 99 sits on the bottom line
			send(m, key(tc.key))
			checkShows(t, m, tc.want, tc.last)
			if header(t, m) != "rec 99" {
				t.Errorf("%s moved the cursor off its header", tc.key)
			}
		})
	}
}

func TestClosingATallLastRecordLeavesNoBlankSpace(t *testing.T) {
	m := newModel(t, append(numbered("filler %02d", 0, 30), keyed(99, 30))...)
	send(m, keys("enter", "enter")...)
	checkShows(t, m, "filler 12", "filler 29", "rec 99") // the last 19 rows fill the body
}

func TestStepsPastTheNewestRecordKeepFollowing(t *testing.T) {
	for _, k := range []string{"down", "j", "pgdown", "tab"} {
		m := newModel(t, keyed(1, 2), keyed(2, 2))
		send(m, key(k))
		if !m.follow {
			t.Errorf("%s on the newest record stopped following", k)
		}
	}
}

func TestDownScrollsThroughATallRecordBeforeMovingOn(t *testing.T) {
	m := sizedModel(t, 120, 8, keyed(1, 20), keyed(2, 1)) // 7-line body, 22-row record
	send(m, key("g"), key("enter"))

	for range 40 {
		before := screen(m)
		send(m, key("j"))
		if header(t, m) == "rec 2" {
			if !strings.Contains(before, "v: 19") {
				t.Fatalf("j left rec 1 before its last row was on screen:\n%s", before)
			}
			break
		}
	}
	if header(t, m) != "rec 2" {
		t.Fatal("j never reached rec 2")
	}
	send(m, key("k"))
	for !strings.Contains(screen(m), "rec 1") {
		send(m, key("k"))
		if got := header(t, m); got != "rec 1" {
			t.Fatalf("k left rec 1 for %q before showing its header", got)
		}
	}
}

func TestPageUpFromInsideARecordShowsAllOfThePreviousRecord(t *testing.T) {
	for _, wrap := range []bool{false, true} {
		m := sizedModel(t, 120, 10, keyed(1, 20), keyed(2, 20))
		if wrap {
			send(m, key("w"))
		}
		send(m, key("E"), key("g"))
		if !pressTo(m, key("j"), func() bool { return m.onHeader() && header(t, m) == "rec 2" }) {
			t.Fatal("j never reached rec 2")
		}
		stepInside(t, m)
		seen := map[string]bool{}
		for range 20 {
			send(m, key("pgup"))
			s := screen(m)
			for i := range 20 {
				if k := fmt.Sprintf("k%02d", i); strings.Contains(s, k) {
					seen[k] = true
				}
			}
		}
		for i := range 20 {
			if k := fmt.Sprintf("k%02d", i); !seen[k] {
				t.Errorf("wrap=%v: PgUp from inside rec 2 never showed rec 1's %s", wrap, k)
			}
		}
	}
}

func TestPagingInsideARecordMovesOnePageEachWay(t *testing.T) {
	long := network()
	long.Data = json.RawMessage("{" + strings.Join(lo.Times(20, func(i int) string {
		return fmt.Sprintf(`"k%02d":%q`, i, strings.Repeat("x", 70))
	}), ",") + "}")
	for name, tc := range map[string]struct {
		rec   record.Record
		width int
		keys  []string
		rows  int // in a page of 8 lines, the 9-line body less one
	}{
		"unwrapped":                  {keyed(1, 20), 120, []string{"enter"}, 8},
		"wrapped":                    {keyed(1, 20), 120, []string{"enter", "w"}, 8},
		"wrapped, three lines a row": {long, 40, []string{"enter", "w"}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			m := sizedModel(t, tc.width, 10, tc.rec)
			send(m, keys(tc.keys...)...)
			stepInside(t, m)
			send(m, keys("down", "down")...) // far enough in for PgUp to overshoot
			from := m.cursor
			if send(m, key("pgdown")); m.cursor != from+tc.rows {
				t.Fatalf("PgDn moved %d rows, want %d", m.cursor-from, tc.rows)
			}
			if send(m, key("pgup")); m.cursor != from {
				t.Errorf("PgUp came back to row %d, want %d", m.cursor, from)
			}
		})
	}
}

func TestPagingFromAHeaderLandsOnHeaders(t *testing.T) {
	recs := lo.Times(12, func(i int) record.Record { return keyed(int64(i+1), 2) })
	m := newModel(t, recs...)
	send(m, key("E"), key("g"))
	for _, k := range []string{"pgdown", "pgdown", "pgup", "pgup"} {
		send(m, key(k))
		header(t, m)
	}
}

func TestWheelNeverParksTheCursorInsideAnUnenteredRecord(t *testing.T) {
	recs := lo.Times(8, func(i int) record.Record { return keyed(int64(i+1), 4) })
	m := newModel(t, recs...)
	send(m, key("E"), key("g"))
	for range 10 {
		send(m, wheelDown)
		header(t, m)
	}
}

func TestRightAtFullDepthStepsInsideAndEscReturns(t *testing.T) {
	flat := network()
	flat.Message, flat.Data = "rec 1", json.RawMessage(`{"a":1,"b":2}`)
	m := newModel(t, flat, keyed(2, 2))
	send(m, filterBy("rec")...)
	send(m, key("g"), key("right"), key("right"))
	if r, _ := m.current(); r.kind != rowCaller {
		t.Fatalf("→ on a fully open record with nothing expandable: row kind %d, want its first row", r.kind)
	}
	send(m, key("down"), key("down"))
	if cursorAt(m) != "b" {
		t.Fatalf("down inside walked to %q, want b", cursorAt(m))
	}
	send(m, key("esc"))
	if header(t, m) != "rec 1" || m.query != "rec" {
		t.Errorf("esc did not return to the record header with the filter kept (query %q)", m.query)
	}
	send(m, keys("right", "E", "E")...)
	if header(t, m) != "rec 1" {
		t.Error("closing every record from inside one did not land on its header")
	}
}

func TestHeaderFoldKeysStepRaggedLevels(t *testing.T) {
	rec := network()
	rec.Data = json.RawMessage(`{"a":{"x":{"y":1}},"b":{"z":2}}`)
	m := newModel(t, rec)
	open := func() string {
		var names []string
		for _, r := range m.rows {
			if r.node != nil && r.node.Open {
				names = append(names, r.node.Key)
			}
		}
		return strings.Join(names, ",")
	}
	send(m, keys("right", "tab", "enter", "esc")...) // a open, its x closed one level below b
	if got := open(); got != "a" {
		t.Fatalf("setup: open %q, want a", got)
	}
	// → opens every node of the shallowest closed level, ← closes every node of
	// the deepest open one.
	for i, step := range [][2]string{{"right", "a,b"}, {"right", "a,x,b"}, {"left", "a,b"}, {"left", ""}, {"right", "a,b"}} {
		if send(m, key(step[0])); open() != step[1] {
			t.Errorf("step %d (%s): open %q, want %q", i, step[0], open(), step[1])
		}
	}
}

func TestTabVisitsEveryExpandableRowInOrder(t *testing.T) {
	plain := network() // flat data: only its header is expandable
	plain.Message, plain.Data = "rec 2", json.RawMessage(`{"n":1}`)
	nested := network()
	nested.Message, nested.Data = "rec 3", json.RawMessage(`{"a":{"x":1},"b":2,"c":[1,{"y":"l1\nl2"}]}`)
	m := newModel(t, appBoot(), plain, nested)
	send(m, key("E"), key("g"))

	want := []string{"rec 2", "rec 3", "a", "c", "1", "y"}
	for _, w := range want {
		if send(m, key("tab")); cursorAt(m) != w {
			t.Fatalf("tab landed on %q, want %q", cursorAt(m), w)
		}
	}
	if send(m, key("tab")); cursorAt(m) != "y" {
		t.Fatalf("tab past the last expandable row moved to %q", cursorAt(m))
	}
	for i := len(want) - 2; i >= 0; i-- {
		if send(m, key("shift+tab")); cursorAt(m) != want[i] {
			t.Fatalf("shift+tab landed on %q, want %q", cursorAt(m), want[i])
		}
	}

	// Closed rows hide what they hold: Tab skips it.
	send(m, keys("E", "g", "tab", "tab", "right", "tab", "tab", "tab")...)
	if cursorAt(m) != "c" {
		t.Errorf("tab over rec 3's first level ended on %q, want c", cursorAt(m))
	}
}

// cursorAt names the cursor row: a header by its message, a node by its key or
// array index, any other row by its text.
func cursorAt(m *Model) string {
	r, _ := m.current()
	switch {
	case r.kind == rowHeader:
		return r.entry.Rec.Message
	case r.node != nil && r.index >= 0:
		return strconv.Itoa(r.index)
	case r.node != nil:
		return r.node.Key
	}
	return r.text
}

func TestFollowWithAnOpenLastRecordStaysOnItsHeader(t *testing.T) {
	m := newModel(t, keyed(1, 2))
	send(m, key("E"))
	send(m, arrivals(keyed(2, 2))...)
	if !m.follow || header(t, m) != "rec 2" {
		t.Fatalf("following: cursor not on the newest header")
	}
	checkShows(t, m, "k01")
}

func TestPageDownPastTallOpenRecordAdvancesFullPage(t *testing.T) {
	recs := append([]record.Record{keyed(1, 40)}, numbered("after %02d", 1, 30)...)
	m := sizedModel(t, 120, 20, recs...)
	send(m, keys("g", "enter")...)
	end := m.recordEnd(0)
	pressTo(m, key("down"), func() bool { return end-(m.offset+m.bodyHeight()-1) <= 2 })
	before := m.offset
	send(m, key("pgdown"))
	if m.offset-before < m.bodyHeight()-2 {
		t.Fatalf("pgdown advanced %d rows (from %d to %d), want at least %d", m.offset-before, before, m.offset, m.bodyHeight()-2)
	}
}

func TestReturningToHeaderFromScrolledBodyBringsHeaderIntoView(t *testing.T) {
	// The row each key is pressed on, with the body scrolled down one row.
	for k, from := range map[string]string{"esc": "k07", "left": "k00", "up": "api_client:87 fetchUser"} {
		t.Run(k, func(t *testing.T) {
			m := sizedModel(t, 120, 10, keyed(1, 20), numbered("after %02d", 1, 5)[0])
			send(m, keys("g", "right", "tab")...)
			pressTo(m, key("down"), func() bool { return m.offset != 0 }) // onto k07, the first row below the screen
			if !pressTo(m, key("up"), func() bool { return cursorAt(m) == from }) || m.offset != 1 {
				t.Fatalf("setup: cursor on %q at offset %d, want %q at 1", cursorAt(m), m.offset, from)
			}
			send(m, key(k))
			if m.cursor != 0 || m.offset != 0 || !strings.Contains(screen(m), "❯") {
				t.Fatalf("%s from scrolled body left cursor=%d, offset=%d:\n%s", k, m.cursor, m.offset, screen(m))
			}
		})
	}
}

func TestFilteringKeepsAScrolledRecordBodyInPlace(t *testing.T) {
	recs := append(numbered("filler %02d", 0, 10), keyed(99, 20))
	m := sizedModel(t, 120, 8, recs...)
	send(m, slices.Concat(keys("g"), slices.Repeat(keys("j"), 10), keys("enter"), slices.Repeat(keys("j"), 12))...)
	if header(t, m) != "rec 99" || m.cursor >= m.offset {
		t.Fatalf("setup: cursor=%d offset=%d, want rec 99's header above the screen", m.cursor, m.offset)
	}
	before := screen(m)
	send(m, filterBy("rec 99")...)
	after := screen(m)
	for _, k := range []string{"k05", "k06", "k07", "k08"} {
		if strings.Contains(before, k) && !strings.Contains(after, k) {
			t.Fatalf("filtering moved %s off the screen:\nbefore:\n%s\nafter:\n%s", k, before, after)
		}
	}
}
