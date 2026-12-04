package ui

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/samber/lo"

	"github.com/esenmx/stratalog/tools/strata/record"
	"github.com/esenmx/stratalog/tools/strata/vmservice"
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
	recs := numbered("filler %02d", 0, 30)
	recs = append(recs, keyed(99, 3))
	m := newModel(t, recs...) // following: rec 99 sits on the bottom line

	send(m, key("l"))
	if s := screen(m); !strings.Contains(s, "k00") || !strings.Contains(s, "k02") {
		t.Errorf("→ on the bottom header left its keys below the screen:\n%s", s)
	}
	if header(t, m) != "rec 99" {
		t.Error("→ moved the cursor off its header")
	}
}

func TestExpandAllOnTheBottomRecordScrollsItIntoView(t *testing.T) {
	recs := numbered("filler %02d", 0, 30)
	recs = append(recs, keyed(99, 3))
	m := newModel(t, recs...)

	send(m, key("enter"))
	if s := screen(m); !strings.Contains(s, "k02") || !strings.Contains(s, "v: 2") {
		t.Errorf("Enter on the bottom header left its rows below the screen:\n%s", s)
	}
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
		for range 100 {
			if send(m, key("j")); m.onHeader() && header(t, m) == "rec 2" {
				break
			}
		}
		if header(t, m) != "rec 2" {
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

func TestPagingFromAHeaderLandsOnHeaders(t *testing.T) {
	recs := make([]record.Record, 12)
	for i := range recs {
		recs[i] = keyed(int64(i+1), 2)
	}
	m := newModel(t, recs...)
	send(m, key("E"), key("g"))
	for _, k := range []string{"pgdown", "pgdown", "pgup", "pgup"} {
		send(m, key(k))
		header(t, m)
	}
}

func TestWheelNeverParksTheCursorInsideAnUnenteredRecord(t *testing.T) {
	recs := make([]record.Record, 8)
	for i := range recs {
		recs[i] = keyed(int64(i+1), 4)
	}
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
	send(m, key("g"), key("right"), key("right"))
	if r, _ := m.current(); r.kind != rowCaller {
		t.Fatalf("→ on a fully open record with nothing expandable: row kind %d, want its first row", r.kind)
	}
	send(m, key("down"), key("down"))
	if cursorAt(m) != "b" {
		t.Fatalf("down inside walked to %q, want b", cursorAt(m))
	}
	send(m, key("esc"))
	if header(t, m) != "rec 1" {
		t.Error("esc did not return to the record header")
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
	send(m, key("right"))
	if got := open(); got != "a,b" {
		t.Errorf("→ opened %q, want the shallowest closed level: a,b", got)
	}
	send(m, key("right"), key("left"))
	if got := open(); got != "a,b" {
		t.Errorf("← left %q open, want only the deepest open level closed: a,b", got)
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
	send(m, key("E"), key("g"))
	for _, k := range []string{"tab", "tab", "right", "tab", "tab", "tab"} {
		send(m, key(k))
	}
	if cursorAt(m) != "c" {
		t.Errorf("tab over rec 3's first level ended on %q, want c", cursorAt(m))
	}
}

// cursorAt names the cursor row: a header by its message, a node by its key or
// array index.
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
	return fmt.Sprint(r.kind)
}

func TestFollowWithAnOpenLastRecordStaysOnItsHeader(t *testing.T) {
	m := newModel(t, keyed(1, 2))
	send(m, key("E"))
	send(m, RecordMsg(vmservice.Item{Rec: keyed(2, 2)}, 0))
	if !m.follow || header(t, m) != "rec 2" {
		t.Fatalf("following: cursor not on the newest header")
	}
	if s := screen(m); !strings.Contains(s, "k01") {
		t.Errorf("following hides the newest record's body:\n%s", s)
	}
}

func TestPageDownPastTallOpenRecordAdvancesFullPage(t *testing.T) {
	recs := append([]record.Record{keyed(1, 40)}, numbered("after %02d", 1, 30)...)
	m := sizedModel(t, 120, 20, recs...)
	send(m, keys("g", "enter")...)
	end := m.recordEnd(0)
	for end-(m.offset+m.bodyHeight()-1) > 2 {
		send(m, key("down"))
	}
	before := m.offset
	send(m, key("pgdown"))
	if m.offset-before < m.bodyHeight()-2 {
		t.Fatalf("pgdown advanced %d rows (from %d to %d), want at least %d", m.offset-before, before, m.offset, m.bodyHeight()-2)
	}
}

func TestReturningToHeaderFromScrolledBodyBringsHeaderIntoView(t *testing.T) {
	for _, k := range []string{"esc", "left", "up"} {
		t.Run(k, func(t *testing.T) {
			m := sizedModel(t, 120, 10, keyed(1, 20), numbered("after %02d", 1, 5)[0])
			send(m, keys("g", "right", "tab")...) // cursor on k00 (row 2)
			for m.offset == 0 {
				send(m, key("down"))
			}
			// Move back onto row 1 (caller) or k00 (row 2) while offset is 1.
			for m.cursor > 1 && k == "up" {
				send(m, key("up"))
			}
			if k == "left" {
				for m.rows[m.cursor].node == nil || m.rows[m.cursor].node.Key != "k00" {
					send(m, key("up"))
				}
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
	send(m, keys("g", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "enter")...)
	for range 12 {
		send(m, key("j"))
	}
	if header(t, m) != "rec 99" || m.cursor >= m.offset {
		t.Fatalf("setup: cursor=%d offset=%d, want rec 99's header above the screen", m.cursor, m.offset)
	}
	before := screen(m)
	send(m, key("/"))
	send(m, typed("rec 99")...)
	send(m, key("enter"))
	after := screen(m)
	for _, k := range []string{"k05", "k06", "k07", "k08"} {
		if strings.Contains(before, k) && !strings.Contains(after, k) {
			t.Fatalf("filtering moved %s off the screen:\nbefore:\n%s\nafter:\n%s", k, before, after)
		}
	}
}
