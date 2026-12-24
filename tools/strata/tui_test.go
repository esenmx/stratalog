package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/samber/lo"

	"github.com/esenmx/stratalog/tools/strata/internal/vmtest"
	"github.com/esenmx/stratalog/tools/strata/record"
	"github.com/esenmx/stratalog/tools/strata/ui"
	"github.com/esenmx/stratalog/tools/strata/vmservice"
)

// startTUI runs env's TUI with args without a terminal, in the caller's
// synctest bubble, and returns once a frame is drawn. Bubble time stands still
// while the target is read, so the first frame already shows it. done gets
// run's error.
func startTUI(ctx context.Context, t *testing.T, env runEnv, args ...string) (screen *syncBuffer, keys *io.PipeWriter, done chan error) {
	t.Helper()
	in, keys := io.Pipe()
	// Frees bubbletea's key reader, and ends a program the test left running.
	t.Cleanup(func() { _ = keys.CloseWithError(io.ErrClosedPipe) })
	screen, done = &syncBuffer{}, make(chan error, 1)
	env.stdout, env.isTTY = screen, true
	env.teaOpts = []tea.ProgramOption{tea.WithInput(in), tea.WithOutput(screen), tea.WithWindowSize(120, 24), tea.WithoutSignalHandler()}
	go func() { done <- env.run(ctx, args) }()
	synctest.Sleep(time.Second)
	return screen, keys, done
}

func TestTUIDrawsItsTarget(t *testing.T) {
	line, err := json.Marshal(wire(1, "captured"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("STRATA_TARGET", "capture.jsonl")
	for name, content := range map[string][]byte{"capture.jsonl": line, "flutter.log": []byte("Launching")} {
		if err := os.WriteFile(name, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Only a live target is "following", and only connectLoop reports one it cannot resolve.
	for name, tc := range map[string]struct {
		args        []string
		row, status string
	}{
		"capture file":   {args: []string{"capture.jsonl"}, row: "captured", status: "replay: capture.jsonl · 1 records · ≥trace · ? help"},
		"stdin":          {args: []string{"-"}, row: "captured", status: "replay: - · 1 records · ≥trace · ? help"},
		"live target":    {args: []string{"flutter.log"}, status: `disconnected: flutter.log: not a VM service URI: "Launching" · 0 records · ≥trace · following · ? help`},
		"env fallback":   {row: "captured", status: "replay: capture.jsonl · 1 records · ≥trace · ? help"},
		"missing target": {args: []string{"missing"}, status: "waiting for missing · 0 records · ≥trace · following · ? help"},
		"filter flags":   {args: []string{"-l", "info", "-L", "app", "-g", "CAPT", "capture.jsonl"}, row: "captured", status: "replay: capture.jsonl · 1 records · ≥info · layers:app · /capt · ? help"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				screen, _, _ := startTUI(t.Context(), t, runEnv{stdin: bytes.NewReader(line)}, tc.args...)
				for _, want := range []string{tc.row, tc.status} {
					if !strings.Contains(screen.String(), want) {
						t.Errorf("screen lacks %q:\n%q", want, screen.String())
					}
				}
			})
		})
	}
}

func TestTUIReturnsOnlyAfterItsWorker(t *testing.T) {
	for name, tc := range map[string]struct {
		end     func(interrupt func(), keys *io.PipeWriter)
		wantErr error
	}{
		"q":                   {end: func(_ func(), keys *io.PipeWriter) { _, _ = io.WriteString(keys, "q") }},
		"interrupt":           {end: func(interrupt func(), _ *io.PipeWriter) { interrupt() }},
		"terminal read error": {end: func(_ func(), keys *io.PipeWriter) { _ = keys.CloseWithError(syscall.EIO) }, wantErr: syscall.EIO},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// The worker's dial calls GetConn, which holds it there past any cancel.
				release := make(chan struct{})
				ctx, interrupt := context.WithCancel(httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{GetConn: func(string) { <-release }}))
				defer interrupt()
				_, keys, done := startTUI(ctx, t, runEnv{}, "ws://127.0.0.1:0") // port 0 always refuses the dial

				tc.end(interrupt, keys)
				synctest.Wait()
				if len(done) > 0 {
					t.Error("run returned while its worker was still dialing")
				}
				close(release)
				synctest.Wait()
				select {
				case err := <-done:
					if !errors.Is(err, tc.wantErr) {
						t.Errorf("run = %v, want %v", err, tc.wantErr)
					}
				default:
					t.Error("run is still going")
				}
			})
		})
	}
}

// runConnectLoop runs connectLoop on target, polling every millisecond, and
// returns what it sent once done reports true or the loop returns.
func runConnectLoop(t *testing.T, target string, done func([]tea.Msg) bool) []tea.Msg {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var mu sync.Mutex
	var msgs []tea.Msg
	connectLoop(ctx, target, true, time.Millisecond, func(m tea.Msg) {
		mu.Lock()
		defer mu.Unlock()
		msgs = append(msgs, m)
		if done(msgs) {
			cancel()
		}
	})
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("connectLoop timed out after sending %d messages", len(msgs))
	}
	mu.Lock()
	defer mu.Unlock()
	return msgs
}

func TestConnectLoopKeepsDedupAcrossReconnects(t *testing.T) {
	// Closes after each history reply, which holds one malformed entry.
	srv := fakeVMServer(t, []map[string]any{{"not": "a record"}, restartHistory[0]}, vmtest.Close)
	third := ui.ConnMsg(ui.Connected, srv+"/ws", 2) // what the http target resolves to
	msgs := runConnectLoop(t, "http"+strings.TrimPrefix(srv, "ws"), func(msgs []tea.Msg) bool { return reflect.DeepEqual(msgs[len(msgs)-1], third) })
	records := reflect.TypeOf(ui.RecordMsg(vmservice.Item{}, 0))
	if n := lo.CountBy(msgs, func(m tea.Msg) bool { return reflect.TypeOf(m) == records }); n != 1 {
		t.Errorf("3 connections to one session sent %d records, want its 1 history record once", n)
	}
}

func TestConnectLoopWaitsForAMissingTarget(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.vmservice")
	msgs := runConnectLoop(t, missing, func([]tea.Msg) bool { return true })
	if want := ui.ConnMsg(ui.Waiting, missing, 0); !reflect.DeepEqual(msgs[0], want) {
		t.Errorf("first message = %#v, want %#v", msgs[0], want)
	}
}

func TestConnectLoopReplaysACaptureFileOnce(t *testing.T) {
	line := `{"v":1,"seq":1,"time":"2026-04-14T06:04:05Z","level":"info","severity":200,"layer":"App","message":"captured"}`
	capture := filepath.Join(t.TempDir(), "capture.jsonl")
	if err := os.WriteFile(capture, []byte(line+"\n{malformed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec, err := record.Decode([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	msgs := runConnectLoop(t, capture, func([]tea.Msg) bool { return false })
	if want := []tea.Msg{ui.RecordMsg(vmservice.Item{Rec: rec}, 0), ui.ConnMsg(ui.Replaying, capture, 1)}; !reflect.DeepEqual(msgs, want) {
		t.Errorf("sent %#v, want %#v", msgs, want)
	}
}

func TestStreamReportsWhyTheConnectionEnded(t *testing.T) {
	dead := deadWS(t)
	rpcErr := vmtest.Serve(t, func(c vmtest.Call) vmtest.End { return c.Fail(-32000, "stream busy") })
	closing := fakeVMServer(t, []map[string]any{{"not": "a record"}, wire(1, "one")}, vmtest.Close)
	for name, tc := range map[string]struct {
		url           string
		wantMalformed int64 // returned: this connection's own count
		wantReason    string
	}{
		"unreachable app":                 {url: dead, wantReason: "app not reachable, retrying"},
		"dropped connection":              {url: closing, wantMalformed: 1, wantReason: "connection lost, retrying"},
		"subscribing fails with an error": {url: rpcErr, wantReason: "streamListen: vmservice: stream busy (code -32000)"},
	} {
		t.Run(name, func(t *testing.T) {
			const base = 7 // malformed events skipped on earlier connections
			var msgs []tea.Msg
			got := stream(t.Context(), tc.url, vmservice.NewDedup(), base, func(m tea.Msg) { msgs = append(msgs, m) })

			if got != tc.wantMalformed {
				t.Errorf("stream returned %d malformed, want %d", got, tc.wantMalformed)
			}
			if len(msgs) == 0 {
				t.Fatal("stream sent nothing")
			}
			last := msgs[len(msgs)-1]
			if want := ui.ConnMsg(ui.Disconnected, tc.wantReason, base+tc.wantMalformed); !reflect.DeepEqual(last, want) {
				t.Errorf("last message = %#v, want %#v", last, want)
			}
		})
	}
}
