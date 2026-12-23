package types

import (
	"strings"
	"testing"
)

func TestProbeDisplayStdoutOriginalBytesOnly(t *testing.T) {
	for _, tc := range []struct {
		expected []string
		actual   string
		show     bool
	}{
		{[]string{"結果"}, "結果", true},
		{[]string{"42"}, "42\r\n", true},
		{[]string{"42\n"}, "42", false},
		{[]string{"42"}, " 42", false},
		{[]string{"42"}, "42\nextra", false},
		{[]string{"42", "42"}, "42", false},
		{nil, "42", false},
		{[]string{" "}, " ", false},
		{[]string{"\xff"}, "\xff", false},
		{[]string{strings.Repeat("a", 256)}, strings.Repeat("a", 256), true},
		{[]string{strings.Repeat("a", 256)}, strings.Repeat("a", 256) + "\n", false},
	} {
		got := ProbeDisplayStdout(VerificationProbe{ExpectedStdout: tc.expected}, tc.actual)
		if tc.show && got != tc.actual || !tc.show && got != "" {
			t.Errorf("expected=%q actual=%q display=%q", tc.expected, tc.actual, got)
		}
	}
}
