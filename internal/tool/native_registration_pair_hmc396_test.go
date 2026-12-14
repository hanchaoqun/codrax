package tool

import (
	"strings"
	"testing"
)

func TestHMC396RegistrationPairScope(t *testing.T) {
	for _, entry := range []string{"full", "skeleton"} {
		t.Run(entry, func(t *testing.T) {
			ctx, _, _, _, path, choice := nativeRegistrationSelectionFixture(t, true)
			nativeRegistrationPublicReadPath(t, ctx, path, true, 100)
			payload := nativeRegistrationSelectionPayload(path, choice)
			row := payload["project_test_observations"].([]map[string]any)[0]
			delete(row, "assertion_ref")
			row["assertion_suite"], row["assertion_id"] = choice.AssertionSuite, "test_value"
			if out := nativeRegistrationPublicEmit(t, ctx, entry, payload); out.Success || !strings.Contains(out.Summary, "assertion_id") {
				t.Fatalf("inconsistent suite and method scope admitted or unexplained: %s", out.Summary)
			}
			row["assertion_id"] = choice.AssertionID
			if out := nativeRegistrationPublicEmit(t, ctx, entry, payload); !out.Success {
				t.Fatal("failed to accept corrected exact pair", out.Summary)
			}
		})
	}
}
