package agent

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestTraceResourceSemanticsAndScanScopeActualFinalizer(t *testing.T) {
	path, err := filepath.Abs("../../eval/fixtures/hmosperf_native_resource_identity/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{"source": "path", "path": path, "view": "event_search", "time_start": .0005, "time_end": .0055, "limit": 40})
	result, err := (&tool.TraceQuery{}).Execute(&types.BusContext{RepoRoot: dir, WorkDir: dir}, args)
	if err != nil || !result.Success {
		t.Fatalf("query: %v %s", err, result.Summary)
	}
	ctx := traceEventInventoryPublicContext([]types.ToolResult{result})
	before, _ := json.Marshal(answerDocObservationLedger(ctx))
	prompt := traceEventInventoryActualFinalizerPrompt(t, ctx)
	// Interpretation rights belong to the same fields as the source values.
	// Check the actual finalizer, not just a standalone prompt constant.
	for _, boundary := range []string{
		"magnitude or bits alone cannot establish a sentinel",
		"do not guess why a name is absent or infer dictionary gaps",
		"数值大小不判占位",
		"未提供不说明字典不全",
	} {
		if !strings.Contains(prompt, boundary) {
			t.Errorf("missing resource interpretation boundary %q", boundary)
		}
	}
	views := traceEventInventoryPromptViews(t, prompt)
	if len(views) != 1 || len(views[0].Inventory.Rows) != 10 {
		t.Fatalf("inventory: %+v", views)
	}
	// Display IDs follow the shared preview order, not the query order.
	// Resolve through the delivered membership, independently of the producer.
	var refs []string
	for _, line := range strings.Split(prompt, "\n") {
		var receipt struct {
			Inventory struct {
				Refs []string `json:"row_refs"`
			} `json:"inventory"`
		}
		if strings.HasPrefix(line, "- {") && json.Unmarshal([]byte(line[2:]), &receipt) == nil && len(receipt.Inventory.Refs) > 0 {
			refs = append(refs, receipt.Inventory.Refs...)
		}
	}
	if len(refs) != 10 {
		t.Fatalf("expected all ten query members, got %v", refs)
	}
	for n, status := range []string{
		"id_present_name_text", "id_present_name_empty", "id_present_name_null",
		"id_present_name_unpublished", "id_null_name_unpublished",
	} {
		pair := `"` + status + `":["` + refs[2*n] + `"]`
		if strings.Count(prompt, pair) != 1 {
			t.Errorf("resource subtype row status missing or repeated: %s", pair)
		}
	}
	rows := views[0].Inventory.Rows
	index := resourceSubtypeIndex(rows, 512)
	if index == "" || resourceSubtypeIndex(rows, len(index)) != index || resourceSubtypeIndex(rows, len(index)-1) != "" {
		t.Fatal("resource navigation must yield to row bytes as a complete unit")
	}
	for _, key := range []string{"resource.sub_type_id", "resource.sub_type_name"} {
		partial := types.CloneTraceEventSemantics(rows[0].Semantics)
		for i, field := range partial.Fields {
			if field.Key == key {
				partial.Fields[i] = types.OmitTraceEventSemanticValue(field, "prompt_budget")
			}
		}
		if !types.ValidateTraceEventSemantics(partial) || resourceSubtypeStatus(partial) != "" {
			t.Errorf("omission of %s was interpreted as source absence", key)
		}
	}
	c := views[0].Inventory.Coverage
	if c.ScanScope == nil || math.Abs(c.ScanScope.TimeStart-.00045) > 1e-12 || math.Abs(c.ScanScope.TimeEnd-.00555) > 1e-12 || c.ScanScope.ObservedCount != 10 || c.ScopeTimeStart != .001 || c.ScopeTimeEnd != .005 {
		t.Fatalf("scan confused with observations: %+v / %+v", c, c.ScanScope)
	}
	if !strings.Contains(prompt, "requested_window=0.000500..0.005500") || !strings.Contains(prompt, "matching_window=0.000450..0.005550") {
		t.Fatal("lookup expansion lost original requested window disclosure")
	}
	if strings.Contains(prompt, `"scope_time_start"`) || !strings.Contains(prompt, `"observed_time_start"`) {
		t.Fatal("ambiguous legacy keys leaked into finalizer")
	}
	for n, want := range []map[string]string{
		{"resource.address_i64": "9007199254740993", "resource.address_bits_hex": "0x0020000000000001", "resource.sub_type_id": "7", "resource.sub_type_name": "缓存|纹理"},
		{"resource.address_i64": "0", "resource.sub_type_name": ""},
		{"resource.address_i64": "-1", "resource.address_bits_hex": "0xffffffffffffffff"},
		{"resource.sub_type_id": "99"},
		{"resource.address_i64": "-9223372036854775808", "resource.address_bits_hex": "0x8000000000000000"},
	} {
		row := views[0].Inventory.Rows[n*2]
		fields := map[string]types.TraceEventSemanticField{}
		if row.Semantics == nil {
			t.Fatal("missing parsed resource fields")
		}
		for _, f := range row.Semantics.Fields {
			fields[f.Key] = f
		}
		for key, value := range want {
			f := fields[key]
			if f.Status != "known" || f.Value == nil || *f.Value != value {
				t.Fatalf("row %d %s: %+v", n, key, f)
			}
		}
		if n == 2 && fields["resource.sub_type_name"].IssueReason != "source_null" || n == 3 && fields["resource.sub_type_name"].IssueReason != "not_published" {
			t.Fatal("null/missing conflated")
		}
		if fields["resource.size"].Unit != "" {
			t.Fatal("resource quantity assumed bytes")
		}
	}
	after, _ := json.Marshal(answerDocObservationLedger(ctx))
	current, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) || !reflect.DeepEqual(current, original) {
		t.Fatal("display mutated source/ledger")
	}
}
