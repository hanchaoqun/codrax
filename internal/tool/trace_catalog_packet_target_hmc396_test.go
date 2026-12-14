package tool

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

func TestHMC396CatalogExecutesTargetAndUnfilteredSeparately(t *testing.T) {
	source := hmc306PublicPCAP(t)
	total := uint64(4)
	if path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != "099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a" {
			t.Fatal("expected pinned original capture")
		}
		source = filepath.Join(t.TempDir(), "capture.pcap")
		if err := os.WriteFile(source, raw, 0600); err != nil {
			t.Fatal(err)
		}
		total = 6101
	}
	ctx, _ := catalogPublicFixture(t)
	ctx.RepoRoot = filepath.Dir(source)
	out, err := (&TraceCatalog{}).Execute(ctx, []byte(`{"queries":[{"view":"packet_flows","packet_target_ip":"192.0.2.253"},{"view":"packet_flows"}]}`))
	if err != nil || !out.Success || len(ctx.Mutable.TraceCatalogs()) != 1 {
		t.Fatal("discover", err, out.Summary)
	}
	c := ctx.Mutable.TraceCatalogs()[0]
	s := c.Snapshot()
	if len(s.Queries) != 2 || s.Queries[0].ID == s.Queries[1].ID {
		t.Fatal("merged or missing plan")
	}
	for _, q := range s.Queries {
		params, _ := json.Marshal(map[string]any{"catalog_query_ref": map[string]string{"catalog_id": s.ID, "query_id": q.ID}})
		r, err := (&TraceQuery{}).Execute(ctx, params)
		if err != nil || !r.Success || len(r.Observations) != 1 {
			t.Fatal("execute", err, r.Summary)
		}
		raw, err := os.ReadFile(r.Observations[0].SourceRef.PayloadRef)
		var result tracequery.Result
		if err != nil || json.Unmarshal(raw, &result) != nil || result.PacketFlows == nil {
			t.Fatal("no native result")
		}
		got, ok := c.Query(q.ID)
		if !ok || len(got.Attempts) != 1 || !bytes.Equal(got.Attempts[0].ExecutedParameters, q.Parameters) {
			t.Fatal("attempt is not the planned query")
		}
		f := result.PacketFlows
		if q.Object.Kind == "packet_target_ip" {
			if f.Target == nil || f.Target.IP != q.Object.ID || f.Target.NonmatchingPackets != total || f.PacketCount != 0 || f.FlowCount == nil || *f.FlowCount != 0 {
				t.Fatal("target miss replaced with other traffic")
			}
		} else if q.Object.Kind != "capture" || f.Target != nil || f.PacketCount != total {
			t.Fatal("unfiltered query inherited target")
		}
		t.Logf("object=%s records=%d scanned=%d", q.Object.Kind, f.PacketCount, total)
	}
}

func TestHMC396CatalogTargetScope(t *testing.T) {
	raw := json.RawMessage(`{"view":"packet_flows","packet_target_ip":"2001:0db8:0:0::1","limit":1}`)
	plan, err := traceCatalogRevalidatePlan(raw, "source")
	if err != nil || plan.Object.Kind != "packet_target_ip" || plan.Object.ID != "2001:db8::1" {
		t.Fatalf("lost target object: %+v %v", plan, err)
	}
	var p traceQueryParams
	if json.Unmarshal(plan.Parameters, &p) != nil || string(p.PacketTargetIP) != `"2001:db8::1"` {
		t.Fatalf("target not in query parameters: %s", plan.Parameters)
	}
	replayed, err := traceCatalogRevalidatePlan(plan.Parameters, "source")
	if err != nil || replayed.Object != plan.Object || string(replayed.Parameters) != string(plan.Parameters) {
		t.Fatalf("different plan after resume: %+v %v", replayed, err)
	}
	for _, bad := range []string{
		`{"view":"packet_inventory","packet_target_ip":"192.0.2.1"}`,
		`{"view":"packet_flows","packet_target_ip":"192.0.2.0/24"}`,
		`{"view":"packet_flows","packet_target_ip":"192.0.2.1","pid":9}`,
		`{"view":"packet_flows","packet_target_ip":null}`,
	} {
		ctx, _ := catalogPublicFixture(t)
		out, _ := (&TraceCatalog{}).Execute(ctx, []byte(`{"queries":[`+bad+`]}`))
		if out.Success || len(ctx.Mutable.TraceCatalogs()) != 0 {
			t.Errorf("installed invalid plan %s", bad)
		}
		if _, err := traceCatalogRevalidatePlan(json.RawMessage(bad), "source"); err == nil {
			t.Errorf("restored invalid plan %s", bad)
		}
	}
}
