package types

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// InstallNativeRegistrationCoverage runs only for the controller-selected
// review of this delivery, regardless of whether all changed code ran.
// Historical identity hints and earlier passes cannot populate it.
func (m *MutableState) InstallNativeRegistrationCoverage(id string, owner *ChangePlan, report *ChangeReport) {
	g := m.NativeTestRegistrationAuthorization()
	if g == nil || g.ID != id || owner == nil || owner.ID != g.Delivery.SourcePlanID ||
		report == nil || report.Channel != ChangeReportChannelPostApplyVerify || report.NormalizeVerificationStatus() != VerificationStatusPassed {
		return
	}
	d, ok := ResolveVerificationDelivery(owner)
	if !ok || !g.Delivery.Equal(d) {
		return
	}
	rows := nativeAssertionReviewCoverage(owner, report)
	if len(rows) == 0 {
		return
	}
	// Only active source contracts are eligible, including after retirement.
	contracts := ChangePlanVerificationBehaviorContracts(owner)
	rows = slices.DeleteFunc(rows, func(r nativeAssertionCoverage) bool {
		for _, c := range g.Contracts {
			if c.ID == r.ref {
				return !slices.ContainsFunc(contracts, func(source WriteBehaviorContract) bool {
					return source.ID == r.ref && nativeRegistrationHash(c) == nativeRegistrationHash(source)
				})
			}
		}
		return true
	})
	m.mu.Lock()
	defer m.mu.Unlock()
	if current := m.nativeTestRegistrationAuthorization; current != nil && current.ID == id && current.contextDigest == m.nativeRegistrationContextDigestLocked() {
		current.covered = rows
	}
}

// Bounded planner view. Never use this preview to decide admission.
func (g *NativeTestRegistrationAuthorization) ReviewedMethodCoverage() string {
	if g == nil || len(g.covered) == 0 {
		return ""
	}
	var b strings.Builder
	for _, r := range g.covered {
		buf, _ := json.Marshal([4]string{r.path, r.suite, r.method, r.ref})
		if b.Len()+len(buf) > 1400 {
			b.WriteString(" (more omitted)")
			break
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.Write(buf)
	}
	return b.String()
}

// Reject atomically so that a mixed request never silently loses an
// assertion. A renamed observation is not new evidence.
type RepeatedNativeAssertionError struct{ path, suite, method, ref string }

func (e *RepeatedNativeAssertionError) Error() string {
	return fmt.Sprintf("Already covered on this delivery: %s %s.%s -> %s. Remove repeated method/contract pairs; register only new directly tested pairs. For missing execution use a separate probe-only plan without replaying prior calls.", e.path, e.suite, e.method, e.ref)
}

func (g *NativeTestRegistrationAuthorization) checkRegistrationDelta(obs []ProjectTestObservation, tests []NativeTestFileVersion) error {
	if len(g.covered) == 0 {
		return nil
	}
	versions := map[string]string{}
	for _, test := range tests {
		versions[test.Path] = test.SHA256
	}
	for _, o := range obs {
		for _, ref := range o.ContractRefs {
			key := nativeAssertionCoverage{o.TestPath, versions[o.TestPath], o.AssertionSuite, o.AssertionID, ref}
			if key.sha != "" && slices.Contains(g.covered, key) {
				return &RepeatedNativeAssertionError{key.path, key.suite, key.method, ref}
			}
		}
	}
	return nil
}
