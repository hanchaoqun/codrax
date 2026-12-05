package tool

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hanchaoqun/codrax/internal/types"
)

// These are spellings of ONE already structured operand, not a shell parser
// or a recipe for execution. Never expand shell constructs or interpret a
// command found in arbitrary prose. Unsupported spellings stay unresolved.
var writeArgDoubleEscapes = strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "$", "\\$", "\x60", "\\\x60")

func operandSpellings(s string) []string {
	single := "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
	double := "\"" + writeArgDoubleEscapes.Replace(s) + "\""
	out := []string{single, double}
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_./:@%+=,-", r))
	}) < 0 {
		out = append(out, s)
	}
	return out
}

// Verify only the designated fragment against known operands. No program is
// inferred and no shell quoting, redirection or expansion is evaluated.
func fixedArgvSpelled(fragment string, argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	for i, arg := range argv {
		if i != 0 {
			n := len(fragment)
			fragment = strings.TrimLeft(fragment, " \t")
			if n == len(fragment) {
				return false
			}
		}
		ok := false
		for _, variant := range operandSpellings(arg) {
			if strings.HasPrefix(fragment, variant) {
				fragment = fragment[len(variant):]
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return fragment == ""
}

// Older mixed declarations have no nominated excerpt. Only recognize a
// complete canonical vector in a code span or with a self-delimited last
// argument. This confirms lexical mention only: it cannot establish request
// intent, authenticate an executable or attribute any directory in the prose.
func legacyCommandMention(raw string, argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	words := make([]string, len(argv))
	for i, arg := range argv {
		variants := operandSpellings(arg)
		words[i] = variants[0]
		if len(variants) == 3 {
			words[i] = variants[2]
		}
	}
	text := strings.Join(words, " ")
	if strings.TrimSpace(raw) == text || strings.Count(raw, "\x60"+text+"\x60") == 1 {
		return true
	}
	if len(words) < 2 || !strings.HasSuffix(words[len(words)-1], "'") || strings.Count(raw, text) != 1 {
		return false
	}
	// Avoid a partial program/quoted operand within a longer shell word.
	i := strings.Index(raw, text)
	end := i + len(text)
	before, _ := utf8.DecodeLastRuneInString(raw[:i])
	after, _ := utf8.DecodeRuneInString(raw[end:])
	// Whitespace following the last argument could introduce MORE argv.
	// Never consume it as a prose boundary. Other spellings can use an
	// explicitly selected request fragment; no program-name heuristics.
	return (i == 0 || unicode.IsSpace(before)) && (end == len(raw) || after > unicode.MaxASCII && unicode.IsPunct(after))
}

const writeConstraintCommandLiteral = "command_request_literal"

// A model-selected substring is not necessarily the complete command: it
// may cut off an operand or start in the middle of a larger word. Accept a
// complete inline-code span or a standalone source line. Arbitrary prose
// boundaries have no reliable shell meaning and do not prove a vector.
func completeCommandFragment(raw, fragment string) bool {
	if fragment == "" || strings.Count(raw, fragment) != 1 {
		return false
	}
	i := strings.Index(raw, fragment)
	end := i + len(fragment)
	left, right := raw[:i], raw[end:]
	if strings.HasSuffix(left, "`") && !strings.HasSuffix(left, "``") && strings.HasPrefix(right, "`") && !strings.HasPrefix(right, "``") && !strings.Contains(fragment, "`") {
		return true
	}
	if j := strings.LastIndexByte(left, '\n'); j >= 0 {
		left = left[j+1:]
	}
	right, _, _ = strings.Cut(right, "\n")
	return strings.TrimSpace(left) == "" && strings.TrimSpace(right) == ""
}

// Optional note selects exactly one span from the CURRENT objective. With
// "cd <dir> && <argv>", both fields are in that same span. Otherwise cwd
// remains a proposal; never borrow a path from elsewhere in the request.
func mixedInvocationOrigin(raw string, spec writeRequestedInvocation, constraints []types.WriteConstraint) (string, error) {
	origin := ""
	for _, c := range constraints {
		if c.Kind != writeConstraintCommandLiteral || c.Target != spec.StdoutRef && c.Target != spec.ExitCodeRef {
			continue
		}
		if origin != "" || c.Target == "" || c.Note == "" || len(c.Note) > 16384 || !completeCommandFragment(raw, c.Note) {
			return "", fmt.Errorf("command_request_literal needs one complete current-request code span or standalone command line and a channel reference from exactly one invocation; when the vector is unclear keep the outcome as an unresolved_command_request")
		}
		if fixedArgvSpelled(c.Note, spec.Argv) {
			origin = types.WriteCommandArgvMention
			continue
		}
		prefix, command, ok := strings.Cut(c.Note, "&&")
		if ok && fixedArgvSpelled(strings.TrimSpace(prefix), []string{"cd", spec.WorkingDir}) && fixedArgvSpelled(strings.TrimSpace(command), spec.Argv) {
			origin = types.WriteCommandScopedMention
			continue
		}
		return "", fmt.Errorf("command_request_literal must exactly spell the proposed arguments; a directory can be cited only in the same cd-and-command fragment")
	}
	if origin == "" && legacyCommandMention(raw, spec.Argv) {
		origin = types.WriteCommandArgvMention
	}
	return origin, nil
}

// File-selected testing may coexist with a separate command. In that mixed
// case do not give an inferred test runner the identity of a user-named
// invocation. A described independent outcome can remain explicit debt
// without inventing a fully specified process.
func bindWriteCommandOrigins(raw string, existingTests int, specs []writeRequestedInvocation, constraints []types.WriteConstraint, contracts []types.WriteBehaviorContract) (pending bool, err error) {
	for _, hint := range constraints {
		if hint.Kind == writeConstraintCommandLiteral {
			found := false
			for _, s := range specs {
				if hint.Target != "" && (hint.Target == s.StdoutRef || hint.Target == s.ExitCodeRef) {
					found = true
					break
				}
			}
			if !found {
				return false, fmt.Errorf("command_request_literal needs a channel reference on its concrete invocation")
			}
		}
	}
	for i, s := range specs {
		explicitOrigin := false
		for _, h := range constraints {
			if h.Kind == writeConstraintCommandLiteral && (h.Target == s.StdoutRef || h.Target == s.ExitCodeRef) {
				explicitOrigin = true
				break
			}
		}
		if existingTests == 0 && !explicitOrigin {
			continue
		}
		origin, e := mixedInvocationOrigin(raw, s, constraints)
		if e != nil {
			return false, e
		}
		if origin == "" {
			return false, fmt.Errorf("command_invocations[%d]: distinguish the existing test run from a separate user request. Keep run_existing_test; omit the runner you chose and only its command-only outcomes. For an independently named command, use constraint kind=command_request_literal, target=one channel's contract ID, note=its complete inline code or standalone command line. If the separate outcome is requested but argv/cwd is unclear, keep its contract with kind=%s, target=contract ID, note=one exact excerpt describing that outcome. No guessed command or rerun is needed", i, types.WriteConstraintUnresolvedCommand)
		}
		for j := range contracts {
			c := &contracts[j]
			if c.CommandObservation != nil && (c.ID == s.StdoutRef || c.ID == s.ExitCodeRef) {
				c.CommandObservation.LiteralSupport = origin
			}
		}
	}
	for _, hint := range constraints {
		if hint.Kind != types.WriteConstraintUnresolvedCommand {
			continue
		}
		if hint.Note == "" || len(hint.Note) > 2048 || strings.Count(raw, hint.Note) != 1 {
			return false, fmt.Errorf("%s requires one unambiguous verbatim current-request excerpt in note (up to 2048 bytes); do not use previous turns or the raw_request echo", hint.Kind)
		}
		var owner *types.WriteBehaviorContract
		for i := range contracts {
			if contracts[i].ID == hint.Target {
				if owner != nil {
					return false, fmt.Errorf("ambiguous unresolved command contract reference")
				}
				owner = &contracts[i]
			}
		}
		if owner == nil || hint.Target == "" || owner.CommandObservation != nil || strings.EqualFold(strings.TrimSpace(string(owner.Polarity)), string(types.WriteBehaviorPolarityObserved)) {
			return false, fmt.Errorf("%s requires an unbound explicit stdout/command_result contract; do not duplicate refs, assert an observation or combine it with a concrete invocation", hint.Kind)
		}
		channel := types.WriteCommandStdout
		switch types.WriteBehaviorContractKind(strings.ToLower(strings.TrimSpace(string(owner.Kind)))) {
		case types.WriteBehaviorStdout:
		case types.WriteBehaviorCommandResult:
			channel = types.WriteCommandUnspecified // a generic result does not say which channel was requested
		default:
			return false, fmt.Errorf("%s requires a stdout or command_result contract", hint.Kind)
		}
		owner.CommandObservation = &types.WriteCommandObservation{Channel: channel, UnresolvedRequestQuote: hint.Note}
		pending = true
	}
	return pending, nil
}

func pendingCommandRepresentable(c types.WriteBehaviorContract, constraints []types.WriteConstraint) bool {
	o := c.CommandObservation
	if o == nil || len(o.Argv) != 0 || o.WorkingDir != "" || o.UnresolvedRequestQuote == "" {
		return false
	}
	if !(c.Kind == types.WriteBehaviorStdout && o.Channel == types.WriteCommandStdout ||
		c.Kind == types.WriteBehaviorCommandResult && o.Channel == types.WriteCommandUnspecified) {
		return false
	}
	n := 0
	for _, hint := range constraints {
		if hint.Kind == types.WriteConstraintUnresolvedCommand && hint.Target == c.ID {
			if hint.Note != o.UnresolvedRequestQuote {
				return false
			}
			n++
		}
	}
	return n == 1
}
