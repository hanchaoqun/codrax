package tracediag

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

// HMC391 increment 2 (HMC-04.3): the one reviewed optional Result addition
// after ThreadIdentities. Every historical schema witness strips exactly this
// field first (resultSchemaBeforeThreadIdentities), so no older hash moves.
// Key-first review: the launch view's result is a small typed record (bounded
// instance, record and relation lists, each with its omitted count). It needs
// no bulk lane, no duplicate key-first owner and no priority override, and it
// stays visible in collection reports through generic detail rendering.
const launchInstancesSchemaAddition = "LaunchInstances|*tracequery.LaunchInstancesResult|launch_instances,omitempty"

func resultSchemaBeforeLaunchInstances(t *testing.T, schema string) string {
	t.Helper()
	schema = resultSchemaBeforePacketDNS(t, schema)
	var previous []string
	count := 0
	for _, field := range strings.Split(schema, ";") {
		if field == launchInstancesSchemaAddition {
			count++
			continue
		}
		previous = append(previous, field)
	}
	if count != 1 {
		t.Fatalf("expected exactly one reviewed optional launch-instances field, got %d", count)
	}
	return strings.Join(previous, ";")
}

func TestHMC391LaunchInstancesResultSchemaAddsOnlyReviewedOptionalField(t *testing.T) {
	typ := reflect.TypeOf(tracequery.Result{})
	_, schema := detailSchemaFingerprint(typ)
	previous := resultSchemaBeforeLaunchInstances(t, schema)
	sum := sha256.Sum256([]byte(previous))
	// The complete Result schema at 9b6bb708f (the thread-identities era).
	const previousFullResult = "1d4f1df51f239e48596725e09fa0342a5d436db10ebc60b55ecbfb9fe511f554"
	if got := hex.EncodeToString(sum[:]); got != previousFullResult {
		t.Fatalf("launch instances changed another Result field: got=%s want=%s", got, previousFullResult)
	}
	if !strings.Contains(schema, "RenderingCandidates|*tracequery.RenderingCandidatesResult|rendering_candidates,omitempty;"+
		launchInstancesSchemaAddition+";WindowStats|*tracequery.WindowStats|window_stats,omitempty;") {
		t.Fatal("reviewed launch-instances declaration position changed")
	}
	if policySkipsDetailField(&nonEventDetailPolicy, typ, "LaunchInstances") || resultMetaFields["LaunchInstances"] {
		t.Fatal("the launch-instances view must stay visible in collection reports")
	}
	for _, present := range []bool{false, true} {
		var result tracequery.Result
		if present {
			result.LaunchInstances = &tracequery.LaunchInstancesResult{}
		}
		raw, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		if _, found := fields["launch_instances"]; found != present {
			t.Fatal("launch instances lost optionality", string(raw))
		}
	}
}
