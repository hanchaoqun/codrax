package tool

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/skill"
)

// EVOLUTION RECORD 2026-11-26 (HMC378 capability 04.7, owner ruling R-378-3 ②
// and the owner's answers R-378-5 §C): a semantic row whose marker records a
// wait is a recorded wait — waiting time of the thread that records it, not
// work that thread executed. Three existing slots of the trace_query
// Description change, and nothing else:
//   - the closed-matrix contract quotes skill.TraceRecordedWaitTeaching once,
//     between the sentence on semantic pricing and the optimization-point
//     mandate (the schema carries the same contract through its one insert);
//   - the semantic span-work row paragraph and the root-cause comparison
//     replace arm say "every semantic row other than a recorded wait" where
//     they said "every semantic row".
// No view, note key, parameter or evidence permission changes, and the engine
// prices nothing differently. Independent literals below reverse exactly
// these three slots, so every older full-description digest stays pinned. The
// h2/h3 dispatch A/B the golden ritual asks for was not run in this lane (no
// model calls): open live debt, recorded in the lane report.

const traceRecordedWaitTeachingLiteral = "A semantic span whose marker records that its thread is waiting for work another thread performs is a recorded wait, not work its own thread executed: its duration is that thread's waiting time. On a thread other than the analysed one such a row never takes host_wakeup_edge_pre_span and is on-chain only as a semantic_chain_interval_relation row. Report it as a wait with its own duration and look for the awaited work on the thread whose wakeup ended the wait; the optimization-point statements about semantic work do not apply to it."

var traceRecordedWaitDescriptionDeltas = [][2]string{
	{
		"never changes the priced value. " + traceRecordedWaitTeachingLiteral + " Semantic work must still be mentioned",
		"never changes the priced value. Semantic work must still be mentioned",
	},
	{
		"Every semantic row other than a recorded wait remains a deterministic optimization point to mention;",
		"Every semantic row remains a deterministic optimization point to mention;",
	},
	{
		"while every semantic row other than a recorded wait stays a deterministic optimization point to mention with its exact raw share of the window;",
		"while every semantic row stays a deterministic optimization point to mention with its exact raw share of the window;",
	},
}

// traceDescriptionBeforeRecordedWaitSHA is the full canonical golden of
// 506357209 (before this evolution), not a regenerated hash.
const traceDescriptionBeforeRecordedWaitSHA = "8e446977d51dd11203f9ca0587e5789f9e070f1f7c0ff3136d098417fd28589c"

func reverseTraceQueryRecordedWaitEvolution(description string) (string, bool) {
	for _, delta := range traceRecordedWaitDescriptionDeltas {
		if strings.Count(description, delta[0]) != 1 || strings.Contains(description, delta[1]) {
			return "", false
		}
		description = strings.Replace(description, delta[0], delta[1], 1)
	}
	if strings.Contains(description, traceRecordedWaitTeachingLiteral) {
		return "", false
	}
	return description, true
}

func traceQueryDescriptionBeforeRecordedWaitEvolution(t *testing.T, description string) string {
	t.Helper()
	description = traceQueryDescriptionBeforeResidenceEvolution(t, description)
	prior, ok := reverseTraceQueryRecordedWaitEvolution(description)
	if !ok {
		t.Fatal("recorded-wait teaching is not the unique approved change of its three slots")
	}
	return prior
}

func TestHMC378TraceQueryRecordedWaitDescriptionOnlyEvolution(t *testing.T) {
	if skill.TraceRecordedWaitTeaching != traceRecordedWaitTeachingLiteral {
		t.Fatal("the quoted teaching changed; record the change as its own evolution")
	}
	description := (&TraceQuery{}).Description()
	prior := traceQueryDescriptionBeforeRecordedWaitEvolution(t, description)
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(prior))); got != traceDescriptionBeforeRecordedWaitSHA {
		t.Fatalf("Description changed outside the exact approved recorded-wait change: %s", got)
	}
	if strings.Count(description, skill.TraceRecordedWaitTeaching) != 1 {
		t.Error("the recorded-wait teaching must appear exactly once in the Description (one source, quoted)")
	}
	if strings.Count(string((&TraceQuery{}).Parameters()), skill.TraceRecordedWaitTeaching) != 1 {
		t.Error("the recorded-wait teaching must appear exactly once in the parameter schema (the contract's one insert)")
	}
	for _, retired := range []string{
		"Every semantic row remains a deterministic optimization point to mention",
		"while every semantic row stays a deterministic optimization point to mention",
	} {
		if strings.Contains(description, retired) || strings.Contains(string((&TraceQuery{}).Parameters()), retired) {
			t.Errorf("the unqualified mandate %q is still model-facing", retired)
		}
	}
	description = traceQueryDescriptionBeforeResidenceEvolution(t, description)
	for name, mutated := range map[string]string{
		"missing":   strings.Replace(description, " "+traceRecordedWaitTeachingLiteral, "", 1),
		"duplicate": description + " " + traceRecordedWaitTeachingLiteral,
		"old_rule":  description + " Every semantic row remains a deterministic optimization point to mention;",
		"unrelated": "unapproved " + description,
	} {
		if other, ok := reverseTraceQueryRecordedWaitEvolution(mutated); ok &&
			fmt.Sprintf("%x", sha256.Sum256([]byte(other))) == traceDescriptionBeforeRecordedWaitSHA {
			t.Errorf("%s unapproved edit was concealed by the reverse projection", name)
		}
	}
}
