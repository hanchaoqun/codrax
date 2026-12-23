package tracediag

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Workbench additions from PR #28 are ordinary detail, not replacements
// for a key-first face. Empty neighbors denote the start/end of the wire
// schema, ignoring private and json:"-" fields just like the original pins.
type workbenchInsertion struct {
	left, right string
	fields      []string
}

var workbenchInsertions = map[reflect.Type][]workbenchInsertion{
	reflect.TypeOf(tracequery.Result{}): {
		{"PacketInventory", "PerfSamplingTree", []string{
			"FrameFunctionBreakdown|*tracequery.WorkbenchQueryFunctionBreakdown|frame_function_breakdown,omitempty",
			"FrameJoint|*types.TraceFrameJointAnalysis|frame_joint_analysis,omitempty",
			"FrameDelay|[]types.TraceFrameDelaySection|declared_frame_delay_sections,omitempty",
		}},
		{"FrameRootCauseBundle", "TargetWindowStates", []string{
			"FrameBlockingDiagnosis|*types.TraceBlockingDiagnosis|frame_blocking_diagnosis,omitempty",
		}},
	},
	reflect.TypeOf(tracequery.WindowStats{}): {
		{"", "Window", []string{
			"BufferWait|*types.TraceBufferWaitAccount|buffer_wait_account,omitempty",
			"FrameRunning|*types.TraceFrameRunningAccount|frame_running_account,omitempty",
		}},
	},
	reflect.TypeOf(tracequery.ChainResult{}): {
		{"", "Target", []string{
			"DependencyWait|*types.TraceDependencyWaitAccount|dependency_wait_account,omitempty",
		}},
	},
	reflect.TypeOf(tracequery.WakeupEdgeCensusPair{}): {
		{"LastTs", "", []string{
			"FirstLine|int|first_line,omitempty",
			"LastLine|int|last_line,omitempty",
		}},
	},
}

func stripWorkbenchFrames(typ reflect.Type, schema string) (string, error) {
	fields := strings.Split(schema, ";")
	nameAt := func(i int) string {
		if i < 0 || i >= len(fields) {
			return ""
		}
		name, _, _ := strings.Cut(fields[i], "|")
		return name
	}
	for _, add := range workbenchInsertions[typ] {
		start := slices.Index(fields, add.fields[0])
		end := start + len(add.fields)
		if start < 0 || end > len(fields) || !slices.Equal(fields[start:end], add.fields) ||
			nameAt(start-1) != add.left || nameAt(end) != add.right {
			return "", fmt.Errorf("%s: expected exactly %v between %q and %q", typ, add.fields, add.left, add.right)
		}
		fields = slices.Delete(fields, start, end)
		for _, field := range add.fields {
			name, _, _ := strings.Cut(field, "|")
			for i := range fields {
				if nameAt(i) == name {
					return "", fmt.Errorf("%s: duplicate %s", typ, name)
				}
			}
		}
	}
	return strings.Join(fields, ";"), nil
}

func schemaBeforeWorkbenchFrames(t *testing.T, typ reflect.Type, schema string) string {
	t.Helper()
	previous, err := stripWorkbenchFrames(typ, schema)
	if err != nil {
		t.Fatal(err)
	}
	return previous
}

func TestHMC414WorkbenchSchemaReverseIsExact(t *testing.T) {
	for typ, additions := range workbenchInsertions {
		_, full := detailSchemaFingerprint(typ)
		prior := schemaBeforeWorkbenchFrames(t, typ, full)
		// No other change can disappear before the historical digest check.
		const extra = "Unreviewed|int|unreviewed,omitempty"
		mutated, want := full+";"+extra, prior+";"+extra
		if additions[len(additions)-1].right == "" {
			mutated, want = extra+";"+full, extra+";"+prior
		}
		if schemaBeforeWorkbenchFrames(t, typ, mutated) != want {
			t.Fatalf("%s: concealed unrelated drift", typ)
		}
		for _, add := range additions {
			for _, field := range add.fields {
				name, _, _ := strings.Cut(field, "|")
				for kind, replacement := range map[string]string{
					"wrong_type": strings.Replace(field, "|", "|other.", 1),
					"required":   strings.TrimSuffix(field, ",omitempty"),
					"duplicate":  field + ";" + field,
					"missing":    extra,
				} {
					if _, err := stripWorkbenchFrames(typ, strings.Replace(full, field, replacement, 1)); err == nil {
						t.Errorf("%s.%s silently accepted %s", typ, name, kind)
					}
				}
			}
			block := strings.Join(add.fields, ";")
			if len(add.fields) > 1 {
				reversed := slices.Clone(add.fields)
				slices.Reverse(reversed)
				if _, err := stripWorkbenchFrames(typ, strings.Replace(full, block, strings.Join(reversed, ";"), 1)); err == nil {
					t.Errorf("%s accepted reordered %s", typ, block)
				}
			}
			moved := strings.Replace(full, block, extra+";"+block, 1)
			if _, err := stripWorkbenchFrames(typ, moved); err == nil {
				t.Errorf("%s accepted relocated %s", typ, block)
			}
		}
	}
}

func TestHMC414WorkbenchFieldsAreOptionalAndRemainDetail(t *testing.T) {
	for _, sample := range []any{
		tracequery.Result{
			FrameFunctionBreakdown: &tracequery.WorkbenchQueryFunctionBreakdown{},
			FrameJoint:             &types.TraceFrameJointAnalysis{},
			FrameDelay:             []types.TraceFrameDelaySection{{}},
			FrameBlockingDiagnosis: &types.TraceBlockingDiagnosis{},
		},
		tracequery.WindowStats{BufferWait: &types.TraceBufferWaitAccount{}, FrameRunning: &types.TraceFrameRunningAccount{}},
		tracequery.ChainResult{DependencyWait: &types.TraceDependencyWaitAccount{}},
		tracequery.WakeupEdgeCensusPair{FirstLine: 1, LastLine: 2},
	} {
		typ := reflect.TypeOf(sample)
		for i, value := range []any{reflect.Zero(typ).Interface(), sample} {
			raw, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			var object map[string]json.RawMessage
			if err := json.Unmarshal(raw, &object); err != nil {
				t.Fatal(err)
			}
			for _, add := range workbenchInsertions[typ] {
				for _, field := range add.fields {
					name, rest, _ := strings.Cut(field, "|")
					_, tag, _ := strings.Cut(rest, "|")
					key := strings.TrimSuffix(tag, ",omitempty")
					if policySkipsDetailField(&nonEventDetailPolicy, typ, name) ||
						(typ == reflect.TypeOf(tracequery.Result{}) && resultMetaFields[name]) {
						t.Errorf("%s.%s lost its detail surface", typ, name)
					}
					if _, found := object[key]; found != (i == 1) {
						t.Errorf("%s.%s: expected JSON %q present=%v", typ, name, key, i == 1)
					}
				}
			}
		}
	}
}
