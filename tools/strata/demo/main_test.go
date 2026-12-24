package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/samber/lo"

	"github.com/esenmx/stratalog/tools/strata/record"
)

// Independent of accents and record.Levels: stratalog's LogLayer constants
// (packages/stratalog/lib/src/layers.dart) and chirp's level names.
var (
	builtinLayers = []string{"App", "State", "Route", "UI", "Network", "Storage", "Auth", "Analytics", "Platform"}
	levelNames    = []string{"trace", "debug", "info", "notice", "success", "warning", "error", "critical", "wtf"}
)

// A 120x30 terminal: anything past these sizes is taller than the screen.
const screenCols, screenRows = 120, 30

type decoded struct {
	record.Record
	data any // nil when the record has no data
}

func TestCaptureDecodesAndCoversEveryCase(t *testing.T) {
	recs, err := lo.MapErr(records(), func(r record.Record, _ int) (decoded, error) {
		line := r.JSON()
		if bytes.ContainsRune(line, '\n') {
			t.Fatalf("record %d spans lines", r.Seq)
		}
		got, err := record.Decode(line)
		if err != nil {
			return decoded{}, err
		}
		d := decoded{Record: got}
		if len(got.Data) > 0 {
			err = json.Unmarshal(got.Data, &d.data)
		}
		return d, err
	})
	if err != nil {
		t.Fatal(err)
	}

	levels := lo.Map(recs, func(r decoded, _ int) string { return r.Level })
	for _, l := range levelNames {
		if !slices.Contains(levels, l) {
			t.Errorf("no %s record", l)
		}
	}
	layers := lo.Map(recs, func(r decoded, _ int) string { return r.Layer })
	for _, l := range builtinLayers {
		if !slices.Contains(layers, l) {
			t.Errorf("no %s record", l)
		}
	}
	for _, r := range recs {
		if r.Color == "" {
			t.Errorf("record %d (%s): no layer color", r.Seq, r.Layer)
		}
	}

	for name, ok := range map[string]func(decoded) bool{
		"custom layer":       func(r decoded) bool { return !slices.Contains(builtinLayers, r.Layer) },
		"no body":            func(r decoded) bool { return r.data == nil && r.Error == "" },
		"error+stack":        func(r decoded) bool { return r.Error != "" && r.Stack != "" },
		"isolate":            func(r decoded) bool { return r.IsolateName != "" },
		"multi-line message": func(r decoded) bool { return strings.Contains(r.Message, "\n") },
		"multi-line value": func(r decoded) bool {
			return someNode(r.data, func(v any) bool { s, ok := v.(string); return ok && strings.Contains(s, "\n") })
		},
		"4-level nesting": func(r decoded) bool { return depth(r.data) >= 5 }, // root + 4
		"array":           func(r decoded) bool { return someNode(r.data, func(v any) bool { _, ok := v.([]any); return ok }) },
		"empty object": func(r decoded) bool {
			return someNode(r.data, func(v any) bool { m, ok := v.(map[string]any); return ok && len(m) == 0 })
		},
		"empty array": func(r decoded) bool {
			return someNode(r.data, func(v any) bool { a, ok := v.([]any); return ok && len(a) == 0 })
		},
		"many keys": func(r decoded) bool { m, ok := r.data.(map[string]any); return ok && len(m) > screenRows },
		"tall value": func(r decoded) bool {
			return someNode(r.data, func(v any) bool { s, ok := v.(string); return ok && len(s) > screenCols*screenRows })
		},
		"tall header": func(r decoded) bool { return len(r.Message) > screenCols*screenRows },
	} {
		if !slices.ContainsFunc(recs, ok) {
			t.Errorf("no %s record", name)
		}
	}
	if len(recs) <= screenRows {
		t.Errorf("%d records: too few to page", len(recs))
	}
}

// testdata/wire_v1.json is what stratalog sends, asserted by its
// vm_stream_writer_test.dart.
func TestAccentsMatchWireFixture(t *testing.T) {
	b, err := os.ReadFile("../testdata/wire_v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var sent struct{ Layers map[string]string }
	if err := json.Unmarshal(b, &sent); err != nil {
		t.Fatal(err)
	}
	if got := lo.PickByKeys(accents, builtinLayers); !maps.Equal(got, sent.Layers) {
		t.Errorf("built-in accents = %v, stratalog sends %v", got, sent.Layers)
	}
}

// depth counts nested containers: 0 for a scalar or nil, 1 for a flat object.
func depth(v any) int {
	var kids []any
	switch v := v.(type) {
	case map[string]any:
		kids = lo.Values(v)
	case []any:
		kids = v
	default:
		return 0
	}
	return 1 + lo.Max(lo.Map(kids, func(k any, _ int) int { return depth(k) }))
}

// someNode reports whether pred holds for v or any value nested in it.
func someNode(v any, pred func(any) bool) bool {
	if pred(v) {
		return true
	}
	switch v := v.(type) {
	case map[string]any:
		return lo.SomeBy(lo.Values(v), func(k any) bool { return someNode(k, pred) })
	case []any:
		return lo.SomeBy(v, func(k any) bool { return someNode(k, pred) })
	}
	return false
}
