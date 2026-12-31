// Package identity defines the immutable report wire identity. A matching
// name alone is not proof of selection, authority or an execution.
package identity

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

func Stem(planID string) string {
	var b strings.Builder
	for _, c := range []byte(planID) {
		if b.Len() == 120 {
			break
		}
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "report"
	}
	return b.String()
}

func ID(planID string, wire []byte) string {
	sum := sha256.Sum256(wire)
	return Stem(planID) + "." + hex.EncodeToString(sum[:]) + ".report.json"
}

// Snapshot serializes a normalized report, including its original evidence.
func Snapshot(planID string, report any) (string, []byte, error) {
	wire, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", nil, err
	}
	return ID(planID, wire), wire, nil
}
