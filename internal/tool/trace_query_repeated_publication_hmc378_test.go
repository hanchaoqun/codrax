package tool

// R-378-7 §6 (instrument finding F2) through the public entry: the same
// trace_query call, executed again over the same capture, must store the same
// payload bytes and mint the same publication ids. The stored payload is named
// by its digest and every observation id of the call is derived from it, so a
// float sum taken in map order (last digits) or a tie left to map order (row
// order) used to give each run its own digest.

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// hmc378RepeatedPublicationCapture: four CPUs, 40 threads of two processes
// in round robin, nanosecond timestamps just above one second (durations
// carry full float mantissas). uniform=true makes every slice equally long.
func hmc378RepeatedPublicationCapture(uniform bool) string {
	type thread struct {
		pid, tgid, prio, cpu int
		comm                 string
	}
	var threads []thread
	for i := 0; i < 24; i++ {
		threads = append(threads, thread{1001 + i, 1000, 120, i % 4, fmt.Sprintf("wa%02d", i)})
	}
	for i := 0; i < 16; i++ {
		threads = append(threads, thread{2001 + i, 2000, 110, i % 4, fmt.Sprintf("wb%02d", i)})
	}
	type line struct {
		ns   int64
		cpu  int
		text string
	}
	var lines []line
	prefix := func(t thread) string { return fmt.Sprintf("%16s-%-5d (%5d)", t.comm, t.pid, t.tgid) }
	stamp := func(ns int64) string { return fmt.Sprintf("%d.%09d", ns/1_000_000_000, ns%1_000_000_000) }
	seed := uint64(7)
	next := func(n int64) int64 {
		seed = seed*6364136223846793005 + 1442695040888963407
		return int64(seed>>33) % n
	}
	for cpu := 0; cpu < 4; cpu++ {
		var mine []thread
		for _, t := range threads {
			if t.cpu == cpu {
				mine = append(mine, t)
			}
		}
		ns := int64(1_200_000_000 + cpu*3_017)
		leftIn := map[int]string{}
		var current *thread
		for round := 0; round < 6; round++ {
			for i := range mine {
				incoming := mine[i]
				run := int64(100_000)
				if !uniform {
					run = 37_000 + next(211_000)
				}
				if current == nil {
					lines = append(lines, line{ns, cpu, fmt.Sprintf("%16s-%-5d (-----) [%03d] .... %s: sched_switch: prev_comm=swapper/%d prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=%s next_pid=%d next_prio=%d",
						"<idle>", 0, cpu, stamp(ns), cpu, incoming.comm, incoming.pid, incoming.prio)})
				} else {
					if state := leftIn[incoming.pid]; state == "D" || state == "S" {
						lead := int64(7_000)
						if !uniform {
							lead = 1_000 + next(30_000)
						}
						lines = append(lines, line{ns - lead, cpu, fmt.Sprintf("%s [%03d] .... %s: sched_wakeup: comm=%s pid=%d prio=%d target_cpu=%03d",
							prefix(*current), cpu, stamp(ns-lead), incoming.comm, incoming.pid, incoming.prio, cpu)})
					}
					state := []string{"D", "R", "S"}[(i+round)%3]
					leftIn[current.pid] = state
					lines = append(lines, line{ns, cpu, fmt.Sprintf("%s [%03d] .... %s: sched_switch: prev_comm=%s prev_pid=%d prev_prio=%d prev_state=%s ==> next_comm=%s next_pid=%d next_prio=%d",
						prefix(*current), cpu, stamp(ns), current.comm, current.pid, current.prio, state, incoming.comm, incoming.pid, incoming.prio)})
				}
				picked := incoming
				current = &picked
				ns += run
			}
		}
		lines = append(lines, line{ns, cpu, fmt.Sprintf("%s [%03d] .... %s: sched_switch: prev_comm=%s prev_pid=%d prev_prio=%d prev_state=S ==> next_comm=swapper/%d next_pid=0 next_prio=120",
			prefix(*current), cpu, stamp(ns), current.comm, current.pid, current.prio, cpu)})
	}
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].ns != lines[j].ns {
			return lines[i].ns < lines[j].ns
		}
		return lines[i].cpu < lines[j].cpu
	})
	var b strings.Builder
	b.WriteString("# tracer: nop\n")
	for _, l := range lines {
		b.WriteString(l.text + "\n")
	}
	return b.String()
}

type hmc378PublicationRun struct {
	payloadDigest string
	payloadBytes  []byte
	observationID []string
	summary       string
}

// hmc378ExecuteOnce runs one trace_query call through the public entry in a
// fresh bus without run memo, so the engine computes the result anew.
func hmc378ExecuteOnce(t *testing.T, dir, view string) hmc378PublicationRun {
	t.Helper()
	ctx := &types.BusContext{RepoRoot: dir, WorkDir: dir}
	params, err := json.Marshal(map[string]any{
		"source": "path", "path": "repeated.systrace", "view": view,
		"pid": 1001, "time_start": 1.2, "time_end": 1.3,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := (&TraceQuery{}).Execute(ctx, params)
	if err != nil || !result.Success {
		t.Fatalf("%s: err=%v summary=%s", view, err, result.Summary)
	}
	run := hmc378PublicationRun{summary: result.Summary}
	for _, observation := range result.Observations {
		run.observationID = append(run.observationID, observation.ID)
		if run.payloadBytes == nil && observation.SourceRef.PayloadRef != "" {
			body, err := os.ReadFile(observation.SourceRef.PayloadRef)
			if err != nil {
				t.Fatal(err)
			}
			run.payloadBytes = body
			sum := sha256.Sum256(body)
			run.payloadDigest = fmt.Sprintf("%x", sum)
		}
	}
	if run.payloadBytes == nil || len(run.observationID) == 0 {
		t.Fatalf("%s: no stored payload or observation (%d observations)", view, len(result.Observations))
	}
	return run
}

func TestHMC378RepeatedTraceQueryPublishesIdenticalPayloadsAndDigests(t *testing.T) {
	for _, uniform := range []bool{false, true} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "repeated.systrace"), []byte(hmc378RepeatedPublicationCapture(uniform)), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, view := range []string{"window_stats", "root_cause_rank", "wakeup_chain"} {
			t.Run(fmt.Sprintf("uniform=%v/%s", uniform, view), func(t *testing.T) {
				first := hmc378ExecuteOnce(t, dir, view)
				for run := 2; run <= 6; run++ {
					again := hmc378ExecuteOnce(t, dir, view)
					if again.payloadDigest != first.payloadDigest {
						t.Fatalf("run %d stored payload %s (%d B), run 1 stored %s (%d B)", run,
							again.payloadDigest[:16], len(again.payloadBytes), first.payloadDigest[:16], len(first.payloadBytes))
					}
					if strings.Join(again.observationID, "\n") != strings.Join(first.observationID, "\n") {
						t.Fatalf("run %d minted other observation ids than run 1 (%d vs %d)", run, len(again.observationID), len(first.observationID))
					}
					if again.summary != first.summary {
						t.Fatalf("run %d published another summary than run 1", run)
					}
				}
			})
		}
	}
}
