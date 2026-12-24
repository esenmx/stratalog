package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/iotest"
	"time"

	"github.com/esenmx/stratalog/tools/strata/internal/vmtest"
	"github.com/esenmx/stratalog/tools/strata/record"
	"github.com/esenmx/stratalog/tools/strata/vmservice"
)

func TestParseCLIPermutationAndModes(t *testing.T) {
	for name, tc := range map[string]struct {
		args    []string
		tty     bool
		target  string // "" = the default, not explicit
		mode    outputMode
		once    bool
		level   int
		layers  []string
		wantErr string
	}{
		"flags after the target": {
			args: []string{"session.jsonl", "--once", "-l", "warning", "-L", "Network,Storage", "-g", "timeout"}, tty: true,
			target: "session.jsonl", mode: modePlain, once: true, level: 5, layers: []string{"network", "storage"},
		},
		"= flag values leave the target alone": {
			args:   []string{"--level=warning", "session.jsonl", "-L=network", "--once"},
			target: "session.jsonl", mode: modePlain, once: true, level: 5, layers: []string{"network"},
		},
		"non-TTY stdout picks plain":  {mode: modePlain},
		"TTY stdout picks the TUI":    {tty: true, mode: modeTUI},
		"stdin dash stays positional": {args: []string{"-", "--json"}, tty: true, target: "-", mode: modeJSON},
		"-- ends the flags":           {args: []string{"--json", "--", "capture.jsonl"}, target: "capture.jsonl", mode: modeJSON},
		"--plain and --json conflict": {args: []string{"--plain", "--json"}, wantErr: "cannot combine"},
		"unknown level":               {args: []string{"-l", "bogus"}, wantErr: "unknown level"},
		"two targets":                 {args: []string{"a.jsonl", "b.jsonl"}, wantErr: "at most one target"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := parseCLI(tc.args, tc.tty, io.Discard)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("parseCLI(%q) = %v, want an error containing %q", tc.args, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseCLI(%q): %v", tc.args, err)
			}
			if cfg.target != cmp.Or(tc.target, defaultTarget) || cfg.explicit != (tc.target != "") || cfg.mode != tc.mode || cfg.once != tc.once || cfg.levelIdx != tc.level {
				t.Errorf("parseCLI(%q) = %+v", tc.args, cfg)
			}
			if got := slices.Sorted(maps.Keys(cfg.layers)); !slices.Equal(got, tc.layers) {
				t.Errorf("layers = %v, want %v", got, tc.layers)
			}
		})
	}
}

// runOK runs strata with args, fails the test on any error, and returns its stdout.
func runOK(t *testing.T, env runEnv, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	env.stdout = &out
	if err := env.run(t.Context(), args); err != nil {
		t.Fatalf("run %q: %v", args, err)
	}
	return out.String()
}

func TestOnceJSONAndReplayFiltering(t *testing.T) {
	srv := fakeVMServer(t, []map[string]any{
		{
			"v": 1, "seq": 1, "time": "2026-04-14T06:04:05Z",
			"level": "trace", "severity": 0, "layer": "State",
			"message": "cart tick",
		},
		{
			"v": 1, "seq": 2, "time": "2026-04-14T06:04:06Z",
			"level": "info", "severity": 200, "layer": "Network",
			"message": "GET /users/42",
			"data":    map[string]any{"status": 200, "name": "Jane"},
		},
		{
			"v": 1, "seq": 3, "time": "2026-04-14T06:04:07Z",
			"level": "error", "severity": 500, "layer": "Storage",
			"message": "insert failed",
			"error":   "SqliteException(787): FOREIGN KEY constraint failed",
		},
	}, vmtest.Close)

	// Flags intentionally placed AFTER target to verify end-to-end arg permutation.
	jsonOut := runOK(t, runEnv{}, srv, "--once", "--json")
	if lines := strings.Split(strings.TrimSpace(jsonOut), "\n"); len(lines) != 3 {
		t.Fatalf("got %d JSON lines, want 3:\n%s", len(lines), jsonOut)
	}

	// Save capture to .jsonl (plus one malformed line) and replay with filters.
	capture := filepath.Join(t.TempDir(), "capture.jsonl")
	if err := os.WriteFile(capture, []byte(jsonOut+"{malformed\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var replayErr bytes.Buffer
	out := runOK(t, runEnv{stderr: &replayErr}, capture, "-l", "info")
	if strings.Contains(out, "cart tick") {
		t.Errorf("trace record leaked past -l info:\n%s", out)
	}
	if !strings.Contains(out, "GET /users/42") || !strings.Contains(out, "FOREIGN KEY constraint failed") {
		t.Errorf("expected info + error with inline error text:\n%s", out)
	}
	if !strings.Contains(replayErr.String(), "skipped 1 malformed") {
		t.Errorf("stderr = %q, want malformed notice", replayErr.String())
	}

	// Replay from stdin "-" with -L storage and -g Foreign; --plain forces CLI even on a TTY.
	got := runOK(t, runEnv{stdin: strings.NewReader(jsonOut), isTTY: true}, "-", "--plain", "-L", "storage", "-g", "Foreign")
	if !strings.Contains(got, "insert failed") || strings.Contains(got, "GET /users/42") {
		t.Errorf("stdin filtered output = %q", got)
	}
}

func TestWaitPollsUntilTheTargetAnswers(t *testing.T) {
	srv := fakeVMServer(t, []map[string]any{wire(1, "booted after wait")}, vmtest.Close)
	for name, before := range map[string]string{
		"target file appears":               "",
		"target resolves but does not dial": deadWS(t),
	} {
		t.Run(name, func(t *testing.T) {
			targetFile := filepath.Join(t.TempDir(), ".flutter.vmservice")
			if before != "" {
				if err := os.WriteFile(targetFile, []byte(before+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			time.AfterFunc(30*time.Millisecond, func() { _ = os.WriteFile(targetFile, []byte(srv+"\n"), 0o600) })

			if out := runOK(t, runEnv{poll: 10 * time.Millisecond}, "--wait", "--once", targetFile); !strings.Contains(out, "booted after wait") {
				t.Errorf("out = %q, want 'booted after wait'", out)
			}
		})
	}
}

// failAfterOneWriter fails every write but the first with err.
type failAfterOneWriter struct {
	err   error
	calls atomic.Int32
}

func (w *failAfterOneWriter) Write(p []byte) (int, error) {
	if w.calls.Add(1) > 1 {
		return 0, w.err
	}
	return len(p), nil
}

// wire is one info record as the app posts it.
func wire(seq int, msg string) map[string]any {
	return map[string]any{"v": 1, "seq": seq, "time": "2026-04-14T06:04:05Z", "level": "info", "severity": 200, "layer": "App", "message": msg}
}

// fakeVMServer serves one isolate, whose connection carries on as end says after the history reply.
func fakeVMServer(t *testing.T, history []map[string]any, end vmtest.End) string {
	t.Helper()
	return fakeVMServerHidingHistory(t, history, end, 0)
}

// fakeVMServerHidingHistory is fakeVMServer whose isolate registers the
// history extension only from its getIsolate call number hiddenFor+1 on;
// negative hides it for good.
func fakeVMServerHidingHistory(t *testing.T, history []map[string]any, end vmtest.End, hiddenFor int32) string {
	t.Helper()
	var inspected atomic.Int32
	return vmtest.Serve(t, func(c vmtest.Call) vmtest.End {
		switch c.Method {
		case "streamListen":
			return c.Reply(map[string]any{"type": "Success"})
		case "getVM":
			return c.Reply(mainVM)
		case "getIsolate":
			rpcs := []string{}
			if n := inspected.Add(1); hiddenFor >= 0 && n > hiddenFor {
				rpcs = append(rpcs, vmservice.HistoryExtension)
			}
			return c.Reply(map[string]any{"extensionRPCs": rpcs})
		case vmservice.HistoryExtension:
			c.Reply(map[string]any{"records": history})
			return end
		}
		return vmtest.Keep
	})
}

var mainVM = map[string]any{"startTime": 1000, "pid": 42, "isolates": []map[string]any{{"id": "isolates/1", "name": "main"}}}

// twoIsolates is a getVM reply listing main and a second isolate named name.
func twoIsolates(name string) map[string]any {
	return map[string]any{"startTime": 1000, "isolates": []map[string]any{
		{"id": "isolates/1", "name": "main"},
		{"id": "isolates/2", "name": name},
	}}
}

func TestWaitInterruptedExitsCleanlyOnlyWhenStreaming(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.vmservice")
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // SIGINT before the target ever appears
	env := runEnv{stdout: io.Discard, stderr: io.Discard, poll: time.Millisecond}
	if err := env.run(ctx, []string{"--plain", "--wait", missing}); err != nil {
		t.Errorf("stream --wait after interrupt = %v, want nil", err)
	}
	if err := env.run(ctx, []string{"--once", "--json", "--wait", missing}); !errors.Is(err, context.Canceled) || err.Error() != "interrupted" {
		t.Errorf("--once --wait after interrupt = %v, want interrupted wrapping context.Canceled", err)
	}
}

func TestOnceInterruptedMidSnapshotOrHistoryPollFails(t *testing.T) {
	t.Run("during history poll", func(t *testing.T) {
		srv := fakeVMServerHidingHistory(t, nil, vmtest.Close, -1)
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(15*time.Millisecond, cancel)

		env := runEnv{stdout: io.Discard, stderr: io.Discard, poll: 2 * time.Millisecond, historyGrace: 5 * time.Second}
		if err := env.run(ctx, []string{"--once", "--json", "--wait", srv}); !errors.Is(err, context.Canceled) || err.Error() != "interrupted" {
			t.Errorf("--once --wait interrupted during history poll = %v, want interrupted wrapping context.Canceled", err)
		}
	})

	t.Run("mid multi-isolate snapshot", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		srv := vmtest.Serve(t, func(c vmtest.Call) vmtest.End {
			switch {
			case c.Method == "getVM":
				return c.Reply(twoIsolates("worker"))
			case c.Method == "getIsolate":
				return c.Reply(map[string]any{"extensionRPCs": []string{vmservice.HistoryExtension}})
			case c.Params.IsolateID == "isolates/1":
				return c.Reply(map[string]any{"records": []map[string]any{wire(1, "partial-ok")}})
			}
			cancel()
			return vmtest.Drop
		})

		var out bytes.Buffer
		env := runEnv{stdout: &out, stderr: io.Discard}
		err := env.run(ctx, []string{"--once", "--plain", srv})
		if !errors.Is(err, context.Canceled) || err.Error() != "interrupted" {
			t.Fatalf("--once interrupted mid-snapshot = %v (stdout = %q), want interrupted wrapping context.Canceled", err, out.String())
		}
	})
}

func TestStdinReplayStopsOnInterruptWhileProducerIdle(t *testing.T) {
	for mode, wantErr := range map[string]error{
		"--plain": nil,
		"--once":  context.Canceled, // it printed only part of its input
	} {
		t.Run(mode, func(t *testing.T) {
			pr, pw := io.Pipe()
			t.Cleanup(func() { _ = pw.Close() })
			go func() {
				_, _ = io.WriteString(pw, `{"v":1,"seq":1,"time":"2026-04-14T06:04:05Z","level":"info","severity":200,"layer":"App","message":"first"}`+"\n")
				// The producer then stays open and silent.
			}()

			ctx, cancel := context.WithCancel(t.Context())
			var out syncBuffer
			env := runEnv{stdin: pr, stdout: &out, stderr: io.Discard}
			done := make(chan error, 1)
			go func() { done <- env.run(ctx, []string{mode, "-"}) }()

			deadline := time.After(3 * time.Second)
			for !strings.Contains(out.String(), "first") {
				select {
				case <-deadline:
					t.Fatal("first record never replayed")
				case <-time.After(time.Millisecond):
				}
			}
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, wantErr) {
					t.Errorf("run after interrupt = %v, want %v", err, wantErr)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("stdin replay ignored the interrupt while the producer was idle")
			}
		})
	}
}

// syncBuffer is a bytes.Buffer safe to read while another goroutine writes.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestReportErrorEscapesEveryLine(t *testing.T) {
	var out bytes.Buffer
	reportError(&out, errors.Join(
		errors.New("isolate w\x1b]0;pwn\x07 (isolates/2) history: timeout"),
		errors.New("isolate b (isolates/3) history: closed"),
	))
	want := "strata: isolate w\\x1b]0;pwn\\x07 (isolates/2) history: timeout\n" +
		"strata: isolate b (isolates/3) history: closed\n"
	if out.String() != want {
		t.Errorf("reportError wrote %q, want %q", out.String(), want)
	}
}

func TestOncePrintsReachableIsolatesThenFailsNamingTheMissedOne(t *testing.T) {
	srv := vmtest.Serve(t, func(c vmtest.Call) vmtest.End {
		switch {
		case c.Method == "getVM":
			return c.Reply(twoIsolates("drift"))
		case c.Method == "getIsolate":
			return c.Reply(map[string]any{"extensionRPCs": []string{vmservice.HistoryExtension}})
		case c.Params.IsolateID == "isolates/1":
			return c.Reply(map[string]any{"records": []map[string]any{wire(1, "reachable")}})
		}
		return c.Fail(113, "isolate is paused")
	})

	var out bytes.Buffer
	env := runEnv{stdout: &out, stderr: io.Discard}
	err := env.run(t.Context(), []string{"--once", "--plain", srv})
	if !strings.Contains(out.String(), "reachable") {
		t.Errorf("stdout = %q, want the reachable isolate's record", out.String())
	}
	if err == nil || !strings.Contains(err.Error(), "drift") {
		t.Errorf("run --once = %v, want an error naming the missed drift isolate", err)
	}
}

func TestOnceWithoutHistoryExtensionFailsUnlessItAppearsWithinGrace(t *testing.T) {
	booted := []map[string]any{wire(1, "booted")}
	for name, tc := range map[string]struct {
		history   []map[string]any
		hiddenFor int32
		grace     time.Duration // zero: the default
		args      []string
		wantOut   string
		wantErr   bool
	}{
		"no --wait fails at once": {
			history: booted, hiddenFor: -1,
			args:    []string{"--once", "--json"},
			wantErr: true,
		},
		"--wait gives up after the grace period": {
			history: booted, hiddenFor: -1, grace: 200 * time.Millisecond,
			args:    []string{"--once", "--json", "--wait"},
			wantErr: true,
		},
		"--wait snapshots once the extension registers": {
			history: booted, hiddenFor: 3, grace: 200 * time.Millisecond,
			args:    []string{"--once", "--plain", "--wait"},
			wantOut: "booted",
		},
		"--wait without a grace set waits the default": {
			history: booted, hiddenFor: 3,
			args:    []string{"--once", "--plain", "--wait"},
			wantOut: "booted",
		},
		"an extension with zero records is an empty success": {
			history: nil, hiddenFor: 0,
			args: []string{"--once", "--json"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv := fakeVMServerHidingHistory(t, tc.history, vmtest.Close, tc.hiddenFor)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()

			var out bytes.Buffer
			env := runEnv{stdout: &out, stderr: io.Discard, poll: 5 * time.Millisecond, historyGrace: tc.grace}
			err := env.run(ctx, append(tc.args, srv))
			if ctx.Err() != nil {
				t.Fatal("run outlived its context instead of a bounded grace period")
			}
			switch {
			case tc.wantErr && (err == nil || !strings.Contains(err.Error(), "configureLogging")):
				t.Errorf("run = %v, want an error naming configureLogging as a likely cause", err)
			case !tc.wantErr && err != nil:
				t.Errorf("run = %v, want success", err)
			}
			if got := strings.TrimSpace(out.String()); !strings.Contains(got, tc.wantOut) || (tc.wantOut == "" && got != "") {
				t.Errorf("stdout = %q, want %q", got, tc.wantOut)
			}
		})
	}
}

// restartHistory is an old session's record, then a new session whose first
// record is trace.
var restartHistory = []map[string]any{
	{"v": 1, "seq": 5, "time": "2026-04-14T06:04:05Z", "level": "error", "severity": 500, "layer": "App", "message": "old session"},
	{"v": 1, "seq": 1, "time": "2026-04-14T06:05:00Z", "level": "trace", "severity": 0, "layer": "App", "message": "boot trace"},
	{"v": 1, "seq": 2, "time": "2026-04-14T06:05:01Z", "level": "error", "severity": 500, "layer": "App", "message": "new session error"},
}

func TestJSONStreamPrintsNoRestartDivider(t *testing.T) {
	srv := fakeVMServer(t, restartHistory, vmtest.Close)
	out := runOK(t, runEnv{}, "--json", "-l", "info", srv)
	lines := slices.Collect(strings.Lines(out))
	for _, line := range lines {
		if _, err := record.Decode([]byte(line)); err != nil {
			t.Errorf("stdout line %q is not a record: %v", line, err)
		}
	}
	if len(lines) != 2 {
		t.Errorf("stdout has %d lines, want the 2 records:\n%s", len(lines), out)
	}
}

func TestReplayKeepsAnUnterminatedLastLineAndLongLines(t *testing.T) {
	line := func(msg string) string {
		return `{"v":1,"seq":1,"time":"2026-04-14T06:04:05Z","level":"info","severity":200,"layer":"App","message":"` + msg + `"}`
	}
	long := strings.Repeat("x", 70*1024)
	for name, tc := range map[string]struct{ in, want string }{
		"last line without a newline": {in: line("first") + "\n" + line("last"), want: "last"},
		"line over 64 KiB":            {in: line(long) + "\n", want: long},
	} {
		t.Run(name, func(t *testing.T) {
			if out := runOK(t, runEnv{stdin: strings.NewReader(tc.in)}, "--plain", "-"); !strings.Contains(out, tc.want) {
				t.Errorf("stdout lacks the record (%d bytes):\n%.200s", len(out), out)
			}
		})
	}
}

func TestStdinReplayWithoutStdinIsEmpty(t *testing.T) {
	if out := runOK(t, runEnv{}, "--plain", "-"); out != "" {
		t.Errorf("replay of an unset stdin = %q, want nothing", out)
	}
}

func TestMissingTargetWithoutWaitSuggestsWait(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.vmservice")
	err := (runEnv{stdout: io.Discard, stderr: io.Discard}).run(t.Context(), []string{"--plain", missing})
	if err == nil || !strings.Contains(err.Error(), "pass --wait") {
		t.Errorf("run on a missing target = %v, want the --wait hint", err)
	}
}

func TestPlainStreamMarksRestartWhoseFirstRecordIsFiltered(t *testing.T) {
	srv := fakeVMServer(t, restartHistory, vmtest.Close)
	out := runOK(t, runEnv{}, "--plain", "-l", "info", srv)
	var got []string
	for line := range strings.Lines(out) {
		switch {
		case strings.Contains(line, "session restarted"):
			got = append(got, "divider")
		case strings.Contains(line, "old session"):
			got = append(got, "old")
		case strings.Contains(line, "new session error"):
			got = append(got, "new")
		default:
			got = append(got, line)
		}
	}
	if want := []string{"old", "divider", "new"}; !slices.Equal(got, want) {
		t.Errorf("plain output = %q, want %q:\n%s", got, want, out)
	}
}

func TestPlainStreamOnDisconnect(t *testing.T) {
	afterHistory := fakeVMServer(t, []map[string]any{wire(1, "one")}, vmtest.Drop)
	onInspect := vmtest.Serve(t, func(c vmtest.Call) vmtest.End {
		if c.Method == "getIsolate" {
			return vmtest.Drop
		}
		return c.Reply(mainVM)
	})
	for name, tc := range map[string]struct {
		srv        string
		noStderr   bool
		wantErr    error
		wantOut    string
		wantStderr string
	}{
		"target disconnect is a clean exit with a note":                 {srv: afterHistory, wantOut: "one", wantStderr: "strata: target disconnected\n"},
		"drop before subscribing fails, run's error carries the report": {srv: onInspect, wantErr: vmservice.ErrClosed},
		"disconnect without stderr does not panic":                      {srv: afterHistory, noStderr: true, wantOut: "one"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			var out, errOut bytes.Buffer
			env := runEnv{stdout: &out, stderr: &errOut}
			if tc.noStderr {
				env.stderr = nil
			}
			if err := env.run(ctx, []string{"--plain", tc.srv}); !errors.Is(err, tc.wantErr) {
				t.Fatalf("run --plain = %v, want %v", err, tc.wantErr)
			}
			if !strings.Contains(out.String(), tc.wantOut) {
				t.Errorf("stdout = %q, want the record delivered before the drop", out.String())
			}
			if got := errOut.String(); got != tc.wantStderr {
				t.Errorf("stderr = %q, want %q", got, tc.wantStderr)
			}
		})
	}
}

// deadWS is a ws:// URL nothing listens on, like a .flutter.vmservice left behind by a dead app.
func deadWS(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func TestOnlyABrokenPipeIsACleanWriteError(t *testing.T) {
	history := []map[string]any{wire(1, "one"), wire(2, "two")}
	capture := filepath.Join(t.TempDir(), "capture.jsonl")
	var lines []byte
	for _, rec := range history {
		b, _ := json.Marshal(rec)
		lines = append(lines, append(b, '\n')...)
	}
	if err := os.WriteFile(capture, lines, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"live stream":     {fakeVMServer(t, history, vmtest.Keep)},
		"--once snapshot": {"--once", fakeVMServer(t, history, vmtest.Close)},
		"replay":          {capture},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			args := append([]string{"--plain"}, args...)
			// A stream that hangs until the deadline returns nil too, hence ctx.Err.
			if err := (runEnv{stdout: &failAfterOneWriter{err: syscall.EPIPE}}).run(ctx, args); err != nil || ctx.Err() != nil {
				t.Errorf("broken pipe returned %v (ctx %v), want nil before the deadline", err, ctx.Err())
			}
			// A full disk cut the capture short: exit 0 would pass it off as complete.
			if err := (runEnv{stdout: &failAfterOneWriter{err: syscall.ENOSPC}}).run(ctx, args); !errors.Is(err, syscall.ENOSPC) {
				t.Errorf("full disk returned %v, want ENOSPC", err)
			}
		})
	}
}

func TestReplayFailsOnAReadError(t *testing.T) {
	env := runEnv{stdin: iotest.ErrReader(syscall.EIO), stdout: io.Discard}
	if err := env.run(t.Context(), []string{"--plain", "-"}); !errors.Is(err, syscall.EIO) {
		t.Errorf("replay of an unreadable stdin = %v, want EIO", err)
	}
}

func TestExplicitTargetIgnoresTheEnvFallback(t *testing.T) {
	t.Setenv("STRATA_TARGET", "ws://127.0.0.1:1/ws")
	missing := filepath.Join(t.TempDir(), "missing.vmservice")

	if _, err := resolveTarget(missing, true); !errors.Is(err, vmservice.ErrWaiting) {
		t.Errorf("explicit resolveTarget = %v, want ErrWaiting", err)
	}
	if got, err := resolveTarget(missing, false); err != nil || got.Value != "ws://127.0.0.1:1/ws" {
		t.Errorf("default resolveTarget = %+v, %v, want the STRATA_TARGET fallback", got, err)
	}
}
