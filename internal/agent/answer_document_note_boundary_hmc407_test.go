package agent

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestHMC407NoteBudgetPreservesCharacters(t *testing.T) {
	for _, word := range []string{"交集", "µs", "🔍", "ASCII"} {
		r, size := utf8.DecodeRuneInString(word)
		for n := 0; n <= size; n++ {
			prefix := strings.Repeat("x", 160-n)
			note := prefix + word + " extra text"
			if n == size {
				prefix += string(r)
			}
			got, err := strconv.Unquote(renderAnswerDocObservationNotes([]string{note}, 1))
			if err != nil || !utf8.ValidString(got) || got != prefix+"…[truncated]" {
				t.Fatalf("cut %d/%d: %q (%v)", n, size, got, err)
			}
		}
	}
}
