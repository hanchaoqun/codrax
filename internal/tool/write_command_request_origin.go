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

func legacyCommandMention(raw string, argv []string) bool {
	return canonicalCommandMention(raw, argv) != ""
}

// Verify one exact canonical spelling of a supplied vector. A mention
// cannot establish request intent, grant execution or attest a directory.
func canonicalCommandMention(raw string, argv []string) string {
	if len(argv) == 0 {
		return ""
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
	left, right, unique := commandFragmentBounds(raw, text)
	if !unique {
		return ""
	}
	if strings.TrimSpace(raw) == text || commandCodeSpan(left, text, right) {
		return text
	}
	if len(words) < 2 || !strings.HasSuffix(words[len(words)-1], "'") {
		return ""
	}
	// Avoid a partial program/quoted operand within a longer shell word.
	before, _ := utf8.DecodeLastRuneInString(left)
	after, _ := utf8.DecodeRuneInString(right)
	// Whitespace following the last argument could introduce MORE argv.
	// Never consume it as a prose boundary. Other spellings can use an
	// explicitly selected request fragment; no program-name heuristics.
	if (left == "" || unicode.IsSpace(before)) && (right == "" || after > unicode.MaxASCII && unicode.IsPunct(after)) {
		return text
	}
	return ""
}

const writeConstraintCommandLiteral = "command_request_literal"

// One wire shape for the schema and the repair path. It is a sibling
// constraint, not a property of a command or its report channel.
const writeCommandOriginTeaching = `Optional in top-level constraints[], never command_invocations[]: {"kind":"` + writeConstraintCommandLiteral + `","target":"<actual channel ID>","note":"<whole command verbatim from request>"}. Copy one actual channel ID (including report_as); only a single cd DIR && command span cites cwd. ` +
	"If argv/cwd is unclear, omit the invocation; use constraints[] kind=" + types.WriteConstraintUnresolvedCommand + ", target=unbound explicit stdout/command_result contract ID, note=unique verbatim current-request excerpt."

func commandFragmentBounds(raw, fragment string) (left, right string, unique bool) {
	if fragment == "" {
		return "", "", false
	}
	left, right, found := strings.Cut(raw, fragment)
	return left, right, found && !strings.Contains(right, fragment)
}

func commandCodeSpan(left, fragment, right string) bool {
	return strings.HasSuffix(left, "`") && !strings.HasSuffix(left, "``") && strings.HasPrefix(right, "`") && !strings.HasPrefix(right, "``") && !strings.Contains(fragment, "`")
}

// A model-selected substring is not necessarily the complete command: it
// may cut off an operand or start in the middle of a larger word. Accept a
// complete inline-code span or a standalone source line. Arbitrary prose
// boundaries have no reliable shell meaning and do not prove a vector.
func completeCommandFragment(raw, fragment string) bool {
	left, right, unique := commandFragmentBounds(raw, fragment)
	if !unique {
		return false
	}
	if commandCodeSpan(left, fragment, right) {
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
func mixedInvocationOrigin(raw string, spec writeRequestedInvocation, constraints []types.WriteConstraint) (origin, quote string, err error) {
	for _, c := range constraints {
		if c.Kind != writeConstraintCommandLiteral || c.Target != spec.StdoutRef && c.Target != spec.ExitCodeRef {
			continue
		}
		if origin != "" || c.Target == "" || c.Note == "" || len(c.Note) > 16384 {
			return "", "", fmt.Errorf("command_request_literal needs one nonempty citation for one channel of the invocation (up to 16384 bytes)")
		}
		quote = c.Note
		if !completeCommandFragment(raw, c.Note) {
			if canonicalCommandMention(raw, spec.Argv) != c.Note {
				return "", "", fmt.Errorf("command_request_literal must cite one complete command in the current request, without added arguments or directory; if argv is unclear keep the outcome as an unresolved_command_request")
			}
			origin = types.WriteCommandArgvMention
			continue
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
		return "", "", fmt.Errorf("command_request_literal must exactly spell the proposed arguments; a directory can be cited only in the same cd-and-command fragment")
	}
	if origin == "" {
		quote = canonicalCommandMention(raw, spec.Argv)
		if quote != "" {
			origin = types.WriteCommandArgvMention
		}
	}
	return origin, quote, nil
}

// File-selected testing may coexist with a separate command. In that mixed
// case do not give an inferred test runner the identity of a user-named
// invocation. A described independent outcome can remain explicit debt
// without inventing a fully specified process.
func bindWriteCommandOrigins(raw string, existingTests int, specs []writeRequestedInvocation, constraints []types.WriteConstraint, contracts []types.WriteBehaviorContract) *types.ToolRepair {
	var problems []string
	var repair types.ToolRepair
	literals := make([][]types.WriteConstraint, len(specs))
	for i, hint := range constraints {
		if hint.Kind != writeConstraintCommandLiteral {
			continue
		}
		found := false
		for j, s := range specs {
			if hint.Target != "" && (hint.Target == s.StdoutRef || hint.Target == s.ExitCodeRef) {
				literals[j] = append(literals[j], hint)
				found = true
				break
			}
		}
		if !found {
			field := fmt.Sprintf("constraints[%d].target", i)
			repair.Fields = append(repair.Fields, field)
			problems = append(problems, field+": command_request_literal needs a channel reference on its concrete invocation")
		}
	}
	for i, s := range specs {
		if existingTests == 0 && len(literals[i]) == 0 {
			continue
		}
		origin, _, err := mixedInvocationOrigin(raw, s, literals[i])
		prefix := fmt.Sprintf("command_invocations[%d]", i)
		var links []string
		for j := range contracts {
			c := &contracts[j]
			if c.CommandObservation == nil || c.ID != s.StdoutRef && c.ID != s.ExitCodeRef {
				continue
			}
			if err == nil && origin != "" {
				c.CommandObservation.LiteralSupport = origin
				continue
			}
			// bindWriteRequestedInvocations already proved a unique owner for
			// each channel. Return only proposal-local paths, never the failed
			// argv, contract IDs or assertions as new evidence.
			channel := c.CommandObservation.Channel
			field := prefix + "." + channel + "_contract_ref"
			if s.inlineReports[channel] {
				repair.Fields = append(repair.Fields, field)
				links = append(links, channel+"→"+field)
				continue
			}
			target := fmt.Sprintf("behavior_contracts[%d]", j)
			if repair.Metadata == nil {
				repair.Metadata = make(map[string]string)
			}
			repair.Fields = append(repair.Fields, field)
			repair.Metadata[field] = target
			links = append(links, channel+"→"+target)
		}
		if err != nil || origin == "" {
			reason := "no unique command in the current request"
			if err != nil {
				reason = err.Error()
			}
			problems = append(problems, prefix+" ("+strings.Join(links, ", ")+"): "+reason)
		}
	}
	if len(problems) == 0 {
		return nil
	}
	repair.Code = "write_command_origin_required"
	repair.Hint = strings.Join(problems, "; ") + ". Fix only flagged entries. Keep run_existing_test, caller behavior and other commands with their channel links. Drop invented processes, their citations and runner-only contracts together. " + writeCommandOriginTeaching
	return &repair
}

func bindUnresolvedCommandRequests(raw string, constraints []types.WriteConstraint, contracts []types.WriteBehaviorContract) (pending bool, err error) {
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

// Only called after typed argv/cwd validation, including on a channel
// collision. A mention cannot attest the channel. Keep the same literal
// boundary and unresolved-quote budget as a normal declaration. No cwd,
// channel, expected output or identifiers survive a failed proposal.
func unboundCommandMentions(raw string, specs []writeRequestedInvocation, constraints []types.WriteConstraint) []string {
	var mentions []string
	for _, spec := range specs {
		_, quote, err := mixedInvocationOrigin(raw, spec, constraints)
		if err != nil {
			continue
		}
		if quote != "" && len(quote) <= 2048 {
			mentions = append(mentions, quote)
		}
	}
	return mentions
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
