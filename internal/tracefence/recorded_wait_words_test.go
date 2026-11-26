package tracefence

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The phrase of a recorded wait has one spelling per language. The other forms
// a face needs — a sentence head, a plural, the compound of a chip, the title
// of the table — are that phrase and nothing else, and the table's titles are
// in the heading set its sibling, the optimization table, belongs to.
func TestRecordedWaitFormsAreOnePhrase(t *testing.T) {
	if RecordedWaitZH != "已记录的等待" || RecordedWaitEN != "recorded wait" {
		t.Fatalf("the phrase of a recorded wait changed: %q / %q", RecordedWaitZH, RecordedWaitEN)
	}
	for form, want := range map[string]string{
		RecordedWaitHeadEN:    "Recorded wait",
		RecordedWaitsEN:       "recorded waits",
		RecordedWaitsHeadEN:   "Recorded waits",
		RecordedWaitChipEN:    "recorded-wait",
		SectionRecordedWaitEN: "Recorded Waits",
		SectionRecordedWaitZH: RecordedWaitZH,
	} {
		if form != want {
			t.Errorf("form %q, want %q", form, want)
		}
		if form == RecordedWaitZH {
			continue
		}
		phrase := strings.TrimSuffix(strings.ReplaceAll(strings.ToLower(form), "-", " "), "s")
		if phrase != RecordedWaitEN {
			t.Errorf("form %q is not the phrase %q", form, RecordedWaitEN)
		}
	}
	titles := SectionOptimizationTitles()
	for _, title := range []string{SectionOptimizationZH, SectionOptimizationEN, SectionRecordedWaitZH, SectionRecordedWaitEN} {
		if !slices.Contains(titles, title) {
			t.Errorf("the heading set of the tables of classified markers lacks %q: %v", title, titles)
		}
	}
	if len(titles) != 4 {
		t.Errorf("the heading set holds two tables in two languages, got %v", titles)
	}
}

// Spelled once: the package source holds exactly one string literal of the
// phrase per language, and every other form is derived from it.
func TestRecordedWaitPhraseIsSpelledOncePerLanguage(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	phrase := regexp.MustCompile(`(?i)已记录的等待|recorded[ -]waits?`)
	var spelled []string
	fset := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && phrase.MatchString(lit.Value) {
				spelled = append(spelled, fset.Position(lit.Pos()).String()+" "+lit.Value)
			}
			return true
		})
	}
	if len(spelled) != 2 {
		t.Fatalf("the phrase is spelled once per language, found %d literals:\n%s", len(spelled), strings.Join(spelled, "\n"))
	}
}
