package types

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Read only the frozen declarations and receipt join. A replay cannot
// grant controller authority or attest the destroyed workspace.
func TestHMC465RegistrationArchive(t *testing.T) {
	dir := os.Getenv("CODRAX_HMC465_PLANS")
	if dir == "" {
		t.Skip("requires §464 B")
	}
	read := func(file string, x any) {
		b, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || json.Unmarshal(b, x) != nil {
			t.Fatalf("missing or invalid %s: %v", file, err)
		}
	}
	var owner, follow ChangePlan
	var review ChangeReport
	const id = "plan-1798705240942153000-65466"
	read(id+".json", &owner)
	read(id+".c8993b85f7f67b02aadd590a0248d8ce7c940de6c83aac5c62374d4f1e7017ba.report.json", &review)
	read("plan-1798705380423428000-65466.json", &follow)
	rows := nativeAssertionReviewCoverage(&owner, &review)
	if len(rows) != 3 || len(follow.ProjectTestObservations) != 3 || follow.NativeTestRegistration == nil {
		t.Fatalf("expected three physical joins: %d", len(rows))
	}
	g := &NativeTestRegistrationAuthorization{covered: rows}
	for _, o := range follow.ProjectTestObservations {
		if g.checkRegistrationDelta([]ProjectTestObservation{o}, follow.NativeTestRegistration.Tests) == nil {
			t.Fatal("admitted repeated assertion", o.ID)
		}
	}
	review.ExistingTestExecutions = nil
	if got := nativeAssertionReviewCoverage(&owner, &review); len(got) != 0 {
		t.Fatal("confidence alone counted as physical coverage")
	}
}

func TestHMC465RegistrationKeys(t *testing.T) {
	g := &NativeTestRegistrationAuthorization{covered: []nativeAssertionCoverage{{"test_x.py", "sha", "m.T", "test_x", "x"}}}
	o := ProjectTestObservation{ID: "other", TestPath: "test_x.py", AssertionSuite: "m.T", AssertionID: "test_x", ContractRefs: []string{"x"}}
	for _, field := range []string{"file", "suite", "method", "contract", "version", "mixed", "same"} {
		c := o
		sha := "sha"
		switch field {
		case "file":
			c.TestPath = "test_y.py"
		case "suite":
			c.AssertionSuite = "n.T"
		case "method":
			c.AssertionID = "test_y"
		case "contract":
			c.ContractRefs = []string{"y"}
		case "version":
			sha = "other"
		case "mixed":
			c.ContractRefs = []string{"y", "x"}
		}
		err := g.checkRegistrationDelta([]ProjectTestObservation{c}, []NativeTestFileVersion{{Path: c.TestPath, SHA256: sha}})
		if (err != nil) != (field == "same" || field == "mixed") {
			t.Fatalf("%s: %v", field, err)
		}
	}
}
