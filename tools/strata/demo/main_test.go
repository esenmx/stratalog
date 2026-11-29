package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/esenmx/stratalog/tools/strata/record"
)

func TestCaptureDecodesAndCoversEveryCase(t *testing.T) {
	levels, layers := map[string]bool{}, map[string]bool{}
	has := map[string]bool{}
	for _, r := range records() {
		line := r.JSON()
		if bytes.Count(line, []byte("\n")) != 0 {
			t.Fatalf("record %d spans lines", r.Seq)
		}
		got, err := record.Decode(line)
		if err != nil {
			t.Fatalf("record %d: %v", r.Seq, err)
		}
		if len(got.Data) > 0 && !json.Valid(got.Data) {
			t.Fatalf("record %d: invalid data", r.Seq)
		}
		levels[got.Level], layers[got.Layer] = true, true
		has["error+stack"] = has["error+stack"] || (got.Error != "" && got.Stack != "")
		has["isolate"] = has["isolate"] || got.IsolateName != ""
		has["multi-line message"] = has["multi-line message"] || strings.Contains(got.Message, "\n")
		has["multi-line value"] = has["multi-line value"] || bytes.Contains(got.Data, []byte(`\n`))
		has["no body"] = has["no body"] || (len(got.Data) == 0 && got.Error == "")
	}
	for _, l := range record.Levels {
		if !levels[l.Name] {
			t.Errorf("no %s record", l.Name)
		}
	}
	for layer := range accents {
		if !layers[layer] {
			t.Errorf("no %s record", layer)
		}
	}
	for c, ok := range has {
		if !ok {
			t.Errorf("no %s record", c)
		}
	}
}
