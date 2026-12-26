package mapping

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wxalerts/pws-gateway/internal/collector/rtl433"
	"github.com/wxalerts/pws-gateway/internal/model"
)

// rawOnPurpose lists, per model, the decoder keys that were reviewed and left
// without a canonical field. A new capture that brings a key not listed here
// fails until someone maps it or adds it.
var rawOnPurpose = map[string][]string{
	"Acurite-5n1":    {"message_type", "mic", "sequence_num"},
	"Acurite-609TXC": {"mic", "status"},
	// Tyre pressure sensor from a passing car, not a weather station.
	"Hyundai-VDO": {"flags", "maybe_battery", "mic", "repeat", "state", "type"},
}

// ruleFields returns every canonical field the default tables can fill from
// source for a model, including the model's quirk rules.
func ruleFields(modelName, source string) []string {
	var out []string
	add := func(rules []Rule) {
		for _, r := range rules {
			if r.Source == source {
				out = append(out, r.Field)
			}
		}
	}
	for _, q := range DefaultQuirks {
		if strings.HasPrefix(modelName, q.Prefix) {
			add(q.Rules)
		}
	}
	add(DefaultRules)
	return out
}

// unaccountedKeys describes every key of msg that is neither metadata, nor
// mapped to a canonical field, nor raw with approval.
func unaccountedKeys(msg *rtl433.Message, r *model.Reading, approved []string) []string {
	var out []string
	for k := range msg.Data {
		if _, inRaw := r.Raw[k]; inRaw {
			if !slices.Contains(approved, k) {
				out = append(out, fmt.Sprintf("key %q of %s is raw but not listed in rawOnPurpose", k, msg.Model))
			}
			continue
		}
		if metadataKeys[k] {
			continue
		}
		mapped := slices.ContainsFunc(ruleFields(msg.Model, k), func(field string) bool {
			_, isField := r.Fields[field]
			_, isFlag := r.Flags[field]
			return isField || isFlag
		})
		if !mapped {
			out = append(out, fmt.Sprintf("key %q of %s is neither canonical nor in raw", k, msg.Model))
		}
	}
	slices.Sort(out)
	return out
}

func TestEveryRealCaptureKeyIsAccountedFor(t *testing.T) {
	files, err := filepath.Glob("../../../testdata/real/*.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no recordings under testdata/real")
	}
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) { checkCapture(t, path) })
	}
}

func checkCapture(t *testing.T, path string) {
	t.Helper()
	lines, err := rtl433.ReadLines(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) == 0 {
		t.Fatal("recording is empty")
	}
	dec := rtl433.Decoder{Location: time.UTC}
	m := New()
	// Each problem is reported once, at the first line that shows it.
	reported := map[string]bool{}
	for i, l := range lines {
		msg, err := dec.Decode(l)
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		r := m.Map(msg, "radio0")
		problems := unaccountedKeys(msg, &r, rawOnPurpose[msg.Model])
		if r.Model != msg.Model || r.ID == "" {
			problems = append(problems, fmt.Sprintf("identity %q %q", r.Model, r.ID))
		}
		if !r.Signal.HasLevel {
			problems = append(problems, "no signal level, capture with -M level")
		}
		for _, p := range problems {
			if !reported[p] {
				reported[p] = true
				t.Errorf("line %d: %s", i+1, p)
			}
		}
	}
}

func TestUnaccountedKeys(t *testing.T) {
	cases := []struct {
		name, line string
		approved   []string
		want       int
	}{
		{"quirk rule counts as mapped", `{"model":"Bresser-7in1","id":1,"uv":4.5,"light_klx":12.5}`, nil, 0},
		{"same key without the quirk is raw", `{"model":"Fineoffset-WH65B","id":1,"uv":820,"uvi":3}`, nil, 1},
		{"approved raw key passes", `{"model":"Fineoffset-WH65B","id":1,"uv":820,"uvi":3}`, []string{"uv"}, 0},
		{"unknown key is reported", `{"model":"Bresser-7in1","id":1,"pm2_5_ug_m3":7}`, nil, 1},
		{"second source for a field is reported", `{"model":"X","id":1,"temperature_C":20,"temperature_F":68}`, nil, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			msg, err := (&rtl433.Decoder{}).Decode([]byte(c.line))
			if err != nil {
				t.Fatal(err)
			}
			r := New().Map(msg, "radio0")
			if got := unaccountedKeys(msg, &r, c.approved); len(got) != c.want {
				t.Errorf("got %v, want %d problems", got, c.want)
			}
		})
	}
}
