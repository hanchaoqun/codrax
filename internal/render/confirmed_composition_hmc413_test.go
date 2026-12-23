package render

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestHMC413ConfirmedCompositionKeepsItsCue(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		for _, dock := range []bool{false, true} {
			r := newTestRenderer(lang)
			var buf bytes.Buffer
			r.SetOutput(&buf)
			if dock {
				r.dock = newDock(&buf)
			}
			emit := r.Emitter()
			notice := Event{Kind: EventOrchestratorNotice, Timestamp: time.Now(), NoticeKind: NoticeFinalizing, Reasoning: "› composing-14"}
			emit(notice)
			if strings.Contains(buf.String(), "↻") {
				t.Fatal("ordinary dispatch announced a retry")
			}
			buf.Reset()
			notice.RetryReason = "transport\nfailure-41"
			emit(notice)
			got := stripAnsiEscapes(buf.String())
			want := "↻ " + stagePhrase("finalize", lang, stagePhraseRetry) + " · transport failure-41"
			if strings.Count(got, want) != 1 || !strings.Contains(got, "composing-14") || r.activity.kind != activityFinalizing {
				t.Errorf("lang=%s dock=%t retry detail or normal cue lost: %q", lang, dock, got)
			}
		}
	}
}
