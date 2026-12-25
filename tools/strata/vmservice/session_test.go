package vmservice

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/esenmx/stratalog/tools/strata/internal/vmtest"
	"github.com/esenmx/stratalog/tools/strata/record"
)

var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func rec(iso, name string, gen int, seq int64) record.Record {
	return record.Record{
		V:           1,
		Seq:         seq,
		IsolateID:   iso,
		IsolateName: name,
		Time:        epoch.Add(time.Duration(gen)*time.Hour + time.Duration(seq)*time.Second),
		Message:     fmt.Sprintf("%s/%d#%d", iso, gen, seq),
	}
}

func TestDedup(t *testing.T) {
	type step struct {
		vmStart   int64 // optional ObserveVM before record
		r         record.Record
		keep      bool
		restarted bool
	}
	for name, steps := range map[string][]step{
		"live drops records already seen in history": {
			{r: rec("a", "main", 0, 1), keep: true},
			{r: rec("a", "main", 0, 2), keep: true},
			{r: rec("a", "main", 0, 2)},
			{r: rec("a", "main", 0, 3), keep: true},
		},
		"history repeated on reconnect is dropped": {
			{vmStart: 100, r: rec("a", "main", 0, 1), keep: true},
			{vmStart: 100, r: rec("a", "main", 0, 1)},
		},
		"seq going back live is a restart, record kept": {
			{r: rec("a", "main", 0, 5), keep: true},
			{r: rec("a", "main", 1, 1), keep: true, restarted: true},
			{r: rec("a", "main", 1, 2), keep: true},
		},
		"restart resets history dedup": {
			{r: rec("a", "main", 0, 2), keep: true},
			{r: rec("a", "main", 1, 1), keep: true, restarted: true},
			{r: rec("a", "main", 1, 1)},
			{r: rec("a", "main", 1, 2), keep: true},
		},
		"history from a writer restarted while disconnected": {
			{r: rec("a", "main", 0, 1), keep: true},
			{r: rec("a", "main", 1, 1), keep: true, restarted: true},
			{r: rec("a", "main", 1, 2), keep: true},
		},
		"live seq going back with older times is not a restart": {
			{r: rec("a", "main", 0, 5), keep: true},
			{r: rec("a", "main", 0, 3), keep: true},
			{r: rec("a", "main", 0, 5)},
		},
		"hot restart replacing main isolate is a restart": {
			{vmStart: 100, r: rec("a", "main", 0, 1), keep: true},
			{vmStart: 100, r: rec("b", "main", 0, 1), keep: true, restarted: true},
		},
		"relaunch with new VM startTime is a restart even with same isolate id": {
			{vmStart: 100, r: rec("a", "main", 0, 1), keep: true},
			{vmStart: 200, r: rec("a", "main", 1, 2), keep: true, restarted: true},
		},
		"worker isolate in same VM is NOT a restart": {
			{vmStart: 100, r: rec("a", "main", 0, 1), keep: true},
			{vmStart: 100, r: rec("w1", "drift", 0, 1), keep: true, restarted: false},
			{vmStart: 100, r: rec("w2", "Isolate.run", 0, 1), keep: true, restarted: false},
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := NewDedup()
			for i, s := range steps {
				if s.vmStart != 0 {
					d.ObserveVM(VMInfo{StartTime: s.vmStart})
				}
				if keep, restarted := d.Observe(s.r); keep != s.keep || restarted != s.restarted {
					t.Errorf("step %d (%s) = keep %v restarted %v, want %v %v",
						i, s.r.Message, keep, restarted, s.keep, s.restarted)
				}
			}
		})
	}
}

func wireRecordAt(seq int64, at time.Time, msg string) map[string]any {
	return map[string]any{
		"v":       1,
		"seq":     seq,
		"time":    at.Format(time.RFC3339Nano),
		"message": msg,
	}
}

type fakeIsolate struct {
	id, name      string
	vmName        string // the name only getVM gives, when name is empty
	history, live []map[string]any
	hang          bool
	inspectErr    bool // answer getIsolate with a JSON-RPC error
	inspectDrop   bool // drop the connection on getIsolate
}

type fakeOpts struct {
	isolates []fakeIsolate
	history  []int64
	live     []int64
	sameTick bool // stamp all records with the exact same timestamp
	abrupt   bool // close right after the history reply (TCP reset)
	hang     bool // never reply to the history call
	// asked receives each history call's isolate ID; it needs room for every call.
	asked chan<- string
}

// fakeVM serves VM service JSON-RPC deterministically without time.Sleep.
func fakeVM(t *testing.T, o fakeOpts) string {
	t.Helper()
	isos := o.isolates
	if len(isos) == 0 {
		at := func(seq int64) time.Time {
			if o.sameTick {
				return epoch
			}
			return epoch.Add(time.Duration(seq) * time.Second)
		}
		var hist, live []map[string]any
		for _, seq := range o.history {
			hist = append(hist, wireRecordAt(seq, at(seq), fmt.Sprintf("seq %d", seq)))
		}
		for _, seq := range o.live {
			live = append(live, wireRecordAt(seq, at(seq), fmt.Sprintf("seq %d", seq)))
		}
		isos = []fakeIsolate{{id: "isolates/1", name: "main", history: hist, live: live, hang: o.hang}}
	}
	byID := map[string]fakeIsolate{}
	var vmStubs []any
	for _, iso := range isos {
		byID[iso.id] = iso
		vmStubs = append(vmStubs, map[string]any{"id": iso.id, "name": cmp.Or(iso.name, iso.vmName)})
	}

	histReplied := 0
	return vmtest.Serve(t, func(c vmtest.Call) vmtest.End {
		switch c.Method {
		case "streamListen":
			c.Reply(map[string]any{"type": "Success"})
		case "getVM":
			c.Reply(map[string]any{"startTime": 1000, "isolates": vmStubs})
		case "getIsolate":
			iso := byID[c.Params.IsolateID]
			switch {
			case iso.inspectDrop:
				return vmtest.Drop
			case iso.inspectErr:
				return c.Fail(-32000, "isolate lookup failed")
			}
			c.Reply(map[string]any{"id": iso.id, "name": iso.name, "extensionRPCs": []string{HistoryExtension}})
		case HistoryExtension:
			iso := byID[c.Params.IsolateID]
			if o.asked != nil {
				o.asked <- iso.id
			}
			event(c, iso.id, iso.name, map[string]any{"not": "a record"})
			for _, rec := range iso.live {
				event(c, iso.id, iso.name, rec)
			}
			if iso.hang {
				return vmtest.Keep
			}
			recs := make([]any, 0, len(iso.history)+1)
			for _, rec := range iso.history {
				recs = append(recs, rec)
			}
			recs = append(recs, map[string]any{"not": "a record"})
			c.Reply(map[string]any{"records": recs})
			histReplied++
			if histReplied == len(isos) {
				if o.abrupt {
					return vmtest.Drop
				}
				return vmtest.Close
			}
		}
		return vmtest.Keep
	})
}

// event pushes a live record on the log stream, as the app would.
func event(c vmtest.Call, isoID, isoName string, rec map[string]any) {
	c.Send(map[string]any{
		"jsonrpc": "2.0",
		"method":  "streamNotify",
		"params": map[string]any{
			"streamId": StreamID,
			"event": map[string]any{
				"kind":          "Extension",
				"extensionKind": EventKind,
				"isolate":       map[string]any{"id": isoID, "name": isoName},
				"extensionData": rec,
			},
		},
	})
}

// dialFake dials url under a timeout context; both the dial and the context are released with the test.
func dialFake(t *testing.T, url string, timeout time.Duration) (context.Context, context.CancelFunc, *Client) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	t.Cleanup(cancel)
	c, err := Dial(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return ctx, cancel, c
}

func label(it Item) string {
	s := it.Rec.Message
	if it.Rec.IsolateName != "" && it.Rec.IsolateName != "main" {
		s = "@" + it.Rec.IsolateName + ":" + s
	}
	if it.Restarted {
		return s + " (R)"
	}
	return s
}

func TestStreamOrdersHistoryAndLive(t *testing.T) {
	for name, tc := range map[string]struct {
		opts      fakeOpts
		want      []string
		malformed int // junk the fake adds per isolate: one live event, one history entry; default 2
	}{
		"live after history": {
			opts: fakeOpts{history: []int64{1, 2, 3}, live: []int64{4, 5}},
			want: []string{"seq 1", "seq 2", "seq 3", "seq 4", "seq 5"},
		},
		"live overlaps history tail": {
			opts: fakeOpts{history: []int64{1, 2, 3}, live: []int64{3, 4}},
			want: []string{"seq 1", "seq 2", "seq 3", "seq 4"},
		},
		"history newer than a held live record": {
			opts: fakeOpts{history: []int64{1, 2, 3, 4}, live: []int64{3}},
			want: []string{"seq 1", "seq 2", "seq 3", "seq 4"},
		},
		"burst overflows the ring": {
			opts: fakeOpts{history: []int64{3, 4, 5}, live: []int64{1, 2, 3, 4, 5}},
			want: []string{"seq 1", "seq 2", "seq 3", "seq 4", "seq 5"},
		},
		"burst overflows the ring on the exact same clock tick": {
			opts: fakeOpts{history: []int64{3, 4, 5}, live: []int64{1, 2, 3, 4, 5}, sameTick: true},
			want: []string{"seq 1", "seq 2", "seq 3", "seq 4", "seq 5"},
		},
		"connection closes right after the history reply": {
			opts: fakeOpts{history: []int64{1, 2}, live: []int64{3}, abrupt: true},
			want: []string{"seq 1", "seq 2", "seq 3"},
		},
		"multiple isolates merge chronologically without a false restart": {
			opts: fakeOpts{isolates: []fakeIsolate{
				{id: "isolates/1", name: "main", history: []map[string]any{
					wireRecordAt(1, epoch.Add(1*time.Second), "m1"),
					wireRecordAt(2, epoch.Add(3*time.Second), "m2"),
				}},
				{id: "isolates/2", name: "drift", history: []map[string]any{
					wireRecordAt(1, epoch.Add(2*time.Second), "d1"),
					wireRecordAt(2, epoch.Add(4*time.Second), "d2"),
				}},
			}},
			want:      []string{"m1", "@drift:d1", "m2", "@drift:d2"},
			malformed: 4,
		},
		"a clock stepping back keeps its isolate's sequence order": {
			opts: fakeOpts{isolates: []fakeIsolate{
				{id: "isolates/1", name: "main", history: []map[string]any{
					wireRecordAt(1, epoch.Add(3*time.Second), "m1"),
					wireRecordAt(2, epoch.Add(1*time.Second), "m2"),
				}},
				{id: "isolates/2", name: "drift", history: []map[string]any{wireRecordAt(1, epoch.Add(2*time.Second), "d1")}},
			}},
			want:      []string{"@drift:d1", "m1", "m2"},
			malformed: 4,
		},
		"a nameless live record takes its isolate's name from getVM": {
			opts: fakeOpts{isolates: []fakeIsolate{
				{id: "isolates/1", name: "main", history: []map[string]any{wireRecordAt(1, epoch, "m1")}},
				{id: "isolates/2", vmName: "drift", live: []map[string]any{wireRecordAt(1, epoch.Add(time.Second), "d1")}},
			}},
			want:      []string{"m1", "@drift:d1"},
			malformed: 4,
		},
	} {
		t.Run(name, func(t *testing.T) {
			url := fakeVM(t, tc.opts)
			ctx, _, c := dialFake(t, url, 5*time.Second)

			var got []string
			err := Stream(ctx, c, NewDedup(), func(it Item) { got = append(got, label(it)) })

			if !errors.Is(err, ErrDisconnected) || !errors.Is(err, ErrClosed) || ctx.Err() != nil {
				t.Fatalf("Stream returned %v (ctx %v), want ErrDisconnected wrapping ErrClosed", err, ctx.Err())
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("emitted %q, want %q", got, tc.want)
			}
			if got, want := c.Malformed(), int64(cmp.Or(tc.malformed, 2)); got != want {
				t.Errorf("Malformed() = %d, want %d", got, want)
			}
		})
	}
}

// Fetches are tracked by isolate ID, so a second one for the same ID could be cut off by a drop.
func TestStreamFetchesAnIsolateListedTwiceOnce(t *testing.T) {
	iso := fakeIsolate{id: "isolates/1", name: "main", history: []map[string]any{wireRecordAt(1, epoch, "m1")}}
	asked := make(chan string, 2)
	url := fakeVM(t, fakeOpts{isolates: []fakeIsolate{iso, iso}, asked: asked})
	ctx, cancel, c := dialFake(t, url, 5*time.Second)

	var got []string
	_ = Stream(ctx, c, NewDedup(), func(it Item) {
		got = append(got, label(it))
		cancel()
	})

	if want := []string{"m1"}; !slices.Equal(got, want) || len(asked) != 1 {
		t.Errorf("emitted %q from %d history fetches, want %q from 1", got, len(asked), want)
	}
}

func TestStreamReleasesLiveWhenHistoryHangs(t *testing.T) {
	defer func(d time.Duration) { historyTimeout = d }(historyTimeout)
	historyTimeout = 100 * time.Millisecond

	url := fakeVM(t, fakeOpts{live: []int64{1, 2, 3}, hang: true})
	ctx, cancel, c := dialFake(t, url, 5*time.Second)

	var got []string
	_ = Stream(ctx, c, NewDedup(), func(it Item) {
		if got = append(got, label(it)); len(got) == 3 {
			cancel()
		}
	})

	if want := []string{"seq 1", "seq 2", "seq 3"}; !slices.Equal(got, want) {
		t.Errorf("emitted %q, want %q", got, want)
	}
}

func TestDedupPrunesBeyondWindowOnly(t *testing.T) {
	d := NewDedup()
	const n = 3*seenWindow + 1
	for seq := int64(1); seq <= n; seq++ {
		d.Observe(rec("a", "main", 0, seq))
	}

	if got := len(d.isolates["a"].seen); got > 2*seenWindow+1 {
		t.Errorf("seen holds %d seqs, want at most %d", got, 2*seenWindow+1)
	}
	if keep, _ := d.Observe(rec("a", "main", 0, n-seenWindow+1)); keep {
		t.Error("a repeat inside the window was kept")
	}
}

func TestPausedWorkerIsolateDoesNotStallMainLive(t *testing.T) {
	// historyTimeout stays at its 5 s default; if main were blocked by the
	// hanging late worker isolate, this 500 ms context would time out!
	url := lateWorkerVM(t,
		func(c vmtest.Call) vmtest.End {
			c.Reply(records(wireRecordAt(1, epoch, "boot")))
			// Now spawn a worker isolate whose history hangs, followed
			// immediately by a live event on main!
			event(c, "isolates/99", "worker", wireRecordAt(1, epoch.Add(time.Second), "worker-1"))
			event(c, "isolates/1", "main", wireRecordAt(2, epoch.Add(2*time.Second), "main-live-2"))
			return vmtest.Keep
		},
		func(vmtest.Call) vmtest.End { return vmtest.Keep }) // isolates/99 never replies (paused isolate).

	ctx, cancel, c := dialFake(t, url, 500*time.Millisecond)

	var got []string
	_ = Stream(ctx, c, NewDedup(), func(it Item) {
		got = append(got, label(it))
		if it.Rec.Message == "main-live-2" {
			cancel()
		}
	})

	if want := []string{"boot", "main-live-2"}; !slices.Equal(got, want) {
		t.Fatalf("emitted %q, want %q without stalling on paused worker", got, want)
	}
}

// lostSelect hides ctx's Done, so Stream's select always takes whatever else is ready, as a real
// one does at random.
type lostSelect struct{ context.Context }

func (lostSelect) Done() <-chan struct{} { return nil }

func TestStreamEmitsNothingAfterCancel(t *testing.T) {
	// Each case cancels at the last item it wants; its name is what comes next.
	for name, want := range map[string][]string{
		"rest of a history batch": {"boot 1"},
		"live record":             {"boot 1", "boot 2"},
		"late history reply":      {"boot 1", "boot 2", "live 3"},
	} {
		t.Run(name, func(t *testing.T) {
			booted, cancelled := make(chan vmtest.Call, 1), make(chan struct{})
			url := lateWorkerVM(t,
				func(c vmtest.Call) vmtest.End {
					booted <- c
					return c.Reply(records(wireRecordAt(1, epoch, "boot 1"), wireRecordAt(2, epoch, "boot 2")))
				},
				func(c vmtest.Call) vmtest.End {
					<-cancelled
					c.Reply(records(wireRecordAt(2, epoch, "worker 2")))
					return vmtest.Close
				})
			ctx, cancel, c := dialFake(t, url, 5*time.Second)
			context.AfterFunc(ctx, func() { close(cancelled) })
			// Stream cannot see ctx's Done, so a cancel it misses must end some other way.
			defer time.AfterFunc(5*time.Second, c.Close).Stop()

			var got []string
			err := Stream(lostSelect{ctx}, c, NewDedup(), func(it Item) {
				if got = append(got, label(it)); len(got) == len(want) {
					cancel()
				}
				if it.Rec.Message == "boot 2" {
					// The initial batch is done, so these arrive live; the worker's waits for its history.
					call := <-booted
					event(call, "isolates/99", "worker", wireRecordAt(1, epoch, "worker 1"))
					event(call, "isolates/1", "main", wireRecordAt(3, epoch, "live 3"))
				}
			})

			if !slices.Equal(got, want) || !errors.Is(err, context.Canceled) {
				t.Errorf("emitted %q then %v, want %q then context.Canceled", got, err, want)
			}
		})
	}
}

func TestSnapshotFetchesIsolateHistoriesConcurrently(t *testing.T) {
	defer func(d time.Duration) { historyTimeout = d }(historyTimeout)
	historyTimeout = time.Minute

	asked := make(chan string, 2)
	url := fakeVM(t, fakeOpts{
		isolates: []fakeIsolate{
			{id: "isolates/1", name: "main", hang: true},
			{id: "isolates/2", name: "drift", hang: true},
		},
		asked: asked,
	})
	ctx, cancel, c := dialFake(t, url, 5*time.Second)

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = Snapshot(ctx, c)
	}()
	defer func() { cancel(); <-done }()
	// Both isolates hang far past ctx, so a sequential fan-out never asks the second.
	for range 2 {
		select {
		case <-asked:
		case <-ctx.Done():
			t.Fatal("Snapshot asked one isolate's history at a time, want every fetch in flight together")
		}
	}
}

func TestSnapshot(t *testing.T) {
	defer func(d time.Duration) { historyTimeout = d }(historyTimeout)
	historyTimeout = 100 * time.Millisecond

	mainIso := fakeIsolate{id: "isolates/1", name: "main", history: []map[string]any{wireRecordAt(1, epoch, "m1")}}
	for name, tc := range map[string]struct {
		isolates  []fakeIsolate
		wantErr   string // empty: Snapshot must succeed
		wantItems []string
	}{
		"merges every isolate's history once, in time order": {
			isolates: []fakeIsolate{
				{id: "isolates/1", name: "main", history: []map[string]any{
					wireRecordAt(1, epoch.Add(2*time.Second), "m1"),
					wireRecordAt(2, epoch, "m2"), // the clock stepped back
				}},
				{id: "isolates/2", name: "drift", history: []map[string]any{wireRecordAt(1, epoch.Add(time.Second), "d1")}},
			},
			wantItems: []string{"@drift:d1", "m1", "m2"},
		},
		"an isolate whose history never replies": {
			// Paused at a breakpoint: the extension never answers.
			isolates:  []fakeIsolate{mainIso, {id: "isolates/2", name: "drift", hang: true}},
			wantErr:   "drift",
			wantItems: []string{"m1"},
		},
		"getIsolate answers an RPC error": {
			isolates:  []fakeIsolate{mainIso, {id: "isolates/2", name: "drift", inspectErr: true}},
			wantErr:   "drift",
			wantItems: []string{"m1"},
		},
		"the only isolate answers an RPC error": {
			isolates: []fakeIsolate{{id: "isolates/2", name: "drift", inspectErr: true}},
			wantErr:  "drift",
		},
		"connection drops during getIsolate": {
			isolates: []fakeIsolate{{id: "isolates/1", name: "main", inspectDrop: true}},
			wantErr:  ErrClosed.Error(),
		},
	} {
		t.Run(name, func(t *testing.T) {
			url := fakeVM(t, fakeOpts{isolates: tc.isolates})
			ctx, _, c := dialFake(t, url, 5*time.Second)

			items, err := Snapshot(ctx, c)
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Errorf("Snapshot err = %v, want one containing %q", err, tc.wantErr)
			}
			got := make([]string, 0, len(items))
			for _, it := range items {
				got = append(got, label(it))
			}
			if !slices.Equal(got, tc.wantItems) {
				t.Errorf("Snapshot items = %q, want %q", got, tc.wantItems)
			}
		})
	}
}

// lateWorkerVM serves a VM with only main; onMain answers main's history request and workerHist
// that of any isolate which shows up later on the live stream.
func lateWorkerVM(t *testing.T, onMain, workerHist func(vmtest.Call) vmtest.End) string {
	t.Helper()
	return vmtest.Serve(t, func(c vmtest.Call) vmtest.End {
		switch c.Method {
		case "streamListen":
			c.Reply(map[string]any{"type": "Success"})
		case "getVM":
			c.Reply(map[string]any{"startTime": 1000, "isolates": []any{map[string]any{"id": "isolates/1", "name": "main"}}})
		case "getIsolate":
			c.Reply(map[string]any{"id": "isolates/1", "name": "main", "extensionRPCs": []string{HistoryExtension}})
		case HistoryExtension:
			if c.Params.IsolateID == "isolates/1" {
				return onMain(c)
			}
			return workerHist(c)
		}
		return vmtest.Keep
	})
}

func records(recs ...map[string]any) map[string]any {
	return map[string]any{"records": recs}
}

func TestStreamPlacesLateIsolateLiveAroundItsHistory(t *testing.T) {
	booted := make(chan vmtest.Call, 1)
	url := lateWorkerVM(t,
		func(c vmtest.Call) vmtest.End {
			booted <- c
			return c.Reply(records(wireRecordAt(1, epoch, "boot")))
		},
		func(c vmtest.Call) vmtest.End {
			return c.Reply(records(wireRecordAt(2, epoch.Add(2*time.Second), "w2")))
		})
	ctx, cancel, c := dialFake(t, url, 5*time.Second)

	var got []string
	_ = Stream(ctx, c, NewDedup(), func(it Item) {
		if got = append(got, label(it)); it.Rec.Message == "boot" {
			// The initial batch is done; a worker now logs around its history snapshot.
			call := <-booted
			event(call, "isolates/99", "worker", wireRecordAt(1, epoch.Add(time.Second), "wa"))
			event(call, "isolates/99", "worker", wireRecordAt(3, epoch.Add(3*time.Second), "wc"))
		}
		if len(got) == 4 {
			cancel()
		}
	})

	if want := []string{"boot", "@worker:wa", "@worker:w2", "@worker:wc"}; !slices.Equal(got, want) {
		t.Errorf("emitted %q, want %q", got, want)
	}
}

func TestStreamMergesLateIsolateAnsweredBeforeTheInitialBatch(t *testing.T) {
	boot := wireRecordAt(1, epoch, "boot")
	var mainCall vmtest.Call
	url := lateWorkerVM(t,
		func(c vmtest.Call) vmtest.End {
			mainCall = c // answered only after the worker
			event(c, "isolates/99", "worker", wireRecordAt(2, epoch.Add(2*time.Second), "w2"))
			return vmtest.Keep
		},
		func(c vmtest.Call) vmtest.End {
			c.Reply(records(wireRecordAt(1, epoch.Add(time.Second), "w1")))
			event(c, "isolates/99", "worker", wireRecordAt(3, epoch.Add(3*time.Second), "w3"))
			// Stream applies main's reply only after the live records ahead of it, so these repeats
			// let the worker's reply in first. If it still loses, the order below is the same.
			for range 500 {
				event(c, "isolates/1", "main", boot)
			}
			mainCall.Reply(records(boot))
			return vmtest.Close
		})
	ctx, _, c := dialFake(t, url, 5*time.Second)

	var got []string
	err := Stream(ctx, c, NewDedup(), func(it Item) { got = append(got, label(it)) })
	if want := []string{"boot", "@worker:w1", "@worker:w2", "@worker:w3"}; !slices.Equal(got, want) || !errors.Is(err, ErrDisconnected) {
		t.Errorf("emitted %q then %v, want %q then ErrDisconnected", got, err, want)
	}
}
