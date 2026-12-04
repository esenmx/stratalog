// Command demo prints a stratalog NDJSON capture that exercises every strata
// TUI case — each built-in layer badge, a custom layer, every level, nested
// data to four levels, arrays, empty containers, multi-line message and
// string, error with stack, a worker isolate, a value and a header taller
// than the screen, a record with many keys, and filler for paging.
//
//	go run ./demo | go run . -     # or: make demo
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/esenmx/stratalog/tools/strata/record"
)

// accents are the layer colors stratalog's LogPalette sends.
var accents = map[string]string{
	"App": "#0087ff", "State": "#5f87d7", "Route": "#008787", "UI": "#875fff",
	"Network": "#0087af", "Storage": "#878700", "Auth": "#5f8700",
	"Analytics": "#0087d7", "Platform": "#8a8a8a", "Payments": "#008700",
}

func main() {
	for _, r := range records() {
		if _, err := os.Stdout.Write(append(r.JSON(), '\n')); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}

// records is the capture, in display order.
func records() []record.Record {
	start := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	var out []record.Record
	add := func(layer, level, msg, data string, edit ...func(*record.Record)) {
		spec := record.Levels[must(record.ParseLevel(level))]
		r := record.Record{
			V: record.SchemaVersion, Seq: int64(len(out) + 1),
			Time:  start.Add(time.Duration(len(out)) * 137 * time.Millisecond),
			Level: spec.Name, Severity: spec.Severity,
			Layer: layer, Color: accents[layer], OnColor: "#1c1c1c",
			Message: msg, File: strings.ToLower(layer) + "_service", Line: 10 + len(out), Method: "handle",
		}
		if data != "" {
			r.Data = json.RawMessage(data)
		}
		for _, e := range edit {
			e(&r)
		}
		out = append(out, r)
	}

	// No body: no disclosure triangle.
	add("App", "info", "demo boot — every strata case follows", "")

	// Depth stepping: → opens one level per press, Enter all of it; Tab jumps
	// between the nested objects and arrays.
	add("Network", "info", "← 200 GET https://api.example.com/users/42", `{
		"status": 200, "method": "GET", "duration_ms": 87,
		"headers": {"content-type": "application/json", "x-request-id": "req-8f3a"},
		"body": {
			"user": {"id": 42, "profile": {"name": "Jane", "tags": ["admin", "beta"], "address": {"city": "Izmir", "zip": "35000"}}},
			"items": [{"id": 1, "price": 9.99, "options": {"gift": true}}, {"id": 2, "price": 4.5, "options": {}}],
			"empty": {}, "none": [], "nothing": null
		}
	}`)

	// Every level, across the built-in layers.
	for _, c := range []struct{ layer, level, msg string }{
		{"State", "trace", "cart notifier rebuilt"},
		{"Route", "debug", "push /orders/8123"},
		{"UI", "notice", "image cache warmed"},
		{"Storage", "success", "migration v12 applied"},
		{"Auth", "warning", "token refresh retried after timeout"},
		{"Platform", "critical", "low memory: trimming caches"},
		{"Analytics", "wtf", "event queue corrupted"},
	} {
		add(c.layer, c.level, c.msg, `{"id": 8123, "status": "ok"}`)
	}

	// Multi-line message and multi-line string value.
	add("State", "info", "checkout state changed\nfrom: cart(3 items)\nto: paying", `{"items": 3}`)
	add("Storage", "debug", "query ran", `{"sql": "SELECT id, total\nFROM orders\nWHERE user_id = 42\nORDER BY created_at DESC", "rows": 12}`)

	// Error with a stack trace.
	add("Network", "error", "→ POST /checkout failed", `{"status": 503, "attempt": 3}`, func(r *record.Record) {
		r.Error = "HttpException: 503 Service Unavailable\nupstream timed out after 30s"
		r.Stack = "#0      ApiClient.post (package:app/api_client.dart:87:7)\n#1      CheckoutRepo.submit (package:app/checkout_repo.dart:41:5)\n#2      CheckoutNotifier.pay (package:app/checkout_notifier.dart:22:9)\n#3      _rootRunUnary (dart:async/zone.dart:1407:47)"
	})

	// Custom layer: badge is a pastel lift of its declared color.
	add("Payments", "info", "order captured", `{"order_id": 8123, "amount": {"value": 42.5, "currency": "EUR"}}`)

	// Worker isolate badge.
	add("Storage", "info", "image decoded off the main isolate", `{"bytes": 482113}`, func(r *record.Record) {
		r.IsolateName = "decoder"
	})

	// Taller than the screen: many keys (↓ scrolls through before moving on).
	keys := lo.Times(40, func(i int) string {
		return fmt.Sprintf(`"prop_%02d": {"value": %d, "seen": %t}`, i, i*7, i%2 == 0)
	})
	add("Analytics", "info", "screen_view with 40 properties", "{"+strings.Join(keys, ",")+"}")

	// Taller than the screen under wrap (w): one long value, one long header.
	add("UI", "debug", "long value — press w to wrap", fmt.Sprintf(`{"html": %q}`,
		"VALUE-START "+strings.Repeat("<div class=\"row\">lorem ipsum dolor sit amet</div> ", 120)+"VALUE-END"))
	add("Platform", "info", "HEADER-START "+strings.Repeat("method channel payload segment ", 150)+"HEADER-END", "")

	// Filler for paging, follow and filtering (/ tick).
	for i := range 40 {
		add([]string{"App", "State", "Route", "Network"}[i%4], "info", fmt.Sprintf("tick %02d", i), fmt.Sprintf(`{"n": %d}`, i))
	}
	return out
}

func must(i int, ok bool) int {
	if !ok {
		panic("unknown level")
	}
	return i
}
