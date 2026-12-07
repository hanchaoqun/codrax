package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The first-request gate replays recorded and scripted states through the
// composition start-up uses and holds the finalizer's first request of each
// to a floor of free allocation. A request that only just fits has no room
// for what differs between two runs of one build, or between a scripted
// exploration and a live one, so "it was sent" is not the bar.
//
// TestFinalizerFirstRequestKeepsAFloorOfItsAllocationFree runs only when it
// is told where the states are:
//
//	CODRAX_REPLAY_GATE_STATES      directory holding one directory per state
//	CODRAX_REPLAY_WORK_BASE        short directory the replays create their
//	                               run directories in (see newReplayLayout)
//	CODRAX_REPLAY_GATE_SHARD       optional i/n: replay the i-th of n shares
//	                               of the entries, so that processes can
//	                               split the work between them
//	CODRAX_REPLAY_RUN_DIR          optional name of the run directory
//	CODRAX_REPLAY_GATE_REPORT_DIR  optional directory for per-entry reports
//
// plus, per state, the variable its script names for the pinned capture.
// The entries are listed here, and every one of them must be measured
// replayGateRunsPerState times: a state that is absent, does not load or
// does not reach its finalizer fails the test. Nothing is skipped once the
// states directory is given.
//
// Every replay is made in a process of its own (TestFinalizerFirstRequestGateRun,
// started by the gate), because that is what a command-line run is: the
// first read of a capture in a process and a later one do not report the
// same line counts and caveats.

const (
	replayGateStatesEnv    = "CODRAX_REPLAY_GATE_STATES"
	replayGateShardEnv     = "CODRAX_REPLAY_GATE_SHARD"
	replayGateReportDirEnv = "CODRAX_REPLAY_GATE_REPORT_DIR"

	// Set by the gate for the process it starts for one replay: the entry,
	// the number of the run, and the directory the measurements go to.
	replayGateEntryEnv = "CODRAX_REPLAY_GATE_ENTRY"
	replayGateRunEnv   = "CODRAX_REPLAY_GATE_RUN"
	replayGateOutEnv   = "CODRAX_REPLAY_GATE_OUT"
)

// replayGateRunsPerState is how often every entry is replayed. One build
// does not always make the same request of one state, so a single run that
// meets the floor proves nothing about the next one; every run must meet it.
const replayGateRunsPerState = 3

// replayGateFloorRule is the free allocation a first request must keep.
type replayGateFloorRule struct {
	// AllocationPermille is the share of the allocation every state keeps
	// free, in thousandths.
	AllocationPermille int
	// AbsoluteBytes is the least any state keeps free; it takes over from
	// the share below the allocation at which the share is smaller.
	AbsoluteBytes int
	// ScriptedGapBytes is what a scripted state keeps free on top. The
	// gate's own floor holds none (R-378-7 §1): the live-over-scripted gap
	// was measured to be the spread between runs of one state.
	ScriptedGapBytes int
}

// replayGateFloor is the one place the gate reads its floor from (R-378-7
// §1): three percent of the allocation for every gated state, real or
// scripted, and never less than 16 KiB, which takes over only below an
// allocation of about 546 KB. The floor is held by the request in its
// smallest registered form, and the dispatch states the same figure on its
// receipt (agent's finalizerRequestFloorBytes): every run checks that the
// two agree.
var replayGateFloor = replayGateFloorRule{AllocationPermille: 30, AbsoluteBytes: 16 * 1024}

// replayGateGapToleranceBytes is the live-over-scripted gap the scripted rule
// was measured to leave on the window that exists both ways (the entry that
// names GapOver): the largest request of the recorded run less the smallest
// request of its script, 76-78 bytes, the spread between runs of one state.
// Run for run, the recorded exploration and its script make the same request
// but for the ordinals of their calls. See replayGateGapCheck for when a gate
// run that measures another gap fails.
const replayGateGapToleranceBytes = 78

func (f replayGateFloorRule) bytes(allocation int, scripted bool) int {
	floor := max((allocation*f.AllocationPermille+999)/1000, f.AbsoluteBytes)
	if scripted {
		floor += f.ScriptedGapBytes
	}
	return floor
}

// replayAllocation is the allocation a finalizer dispatch plans for an
// adapter that declares windowTokens and, when positive, outputCapTokens:
// the window in bytes, less the eighth of it no request may spend, less the
// output cap in bytes. The gate never takes its allocation from here: that
// comes from the dispatch. This is the same arithmetic written a second time
// so the gate can say which window or output cap a request would need, and
// every run checks it against the dispatch's own figure.
func replayAllocation(windowTokens, outputCapTokens int) int {
	window := windowTokens * types.BytesPerToken
	allocation := window - window/8
	if outputCapTokens > 0 {
		allocation = max(0, allocation-outputCapTokens*types.BytesPerToken)
	}
	return allocation
}

// replayNeededAllocation is the smallest allocation at which a request of
// contentBytes keeps the floor free.
func (f replayGateFloorRule) neededAllocation(contentBytes int, scripted bool) int {
	needed := contentBytes
	for needed-contentBytes < f.bytes(needed, scripted) {
		needed = contentBytes + f.bytes(needed, scripted)
	}
	return needed
}

// replayMinWindowTokens is the smallest context window, in tokens, whose
// allocation is at least neededBytes with the given output cap.
func replayMinWindowTokens(neededBytes, outputCapTokens int) int {
	lo, hi := 0, 1
	for replayAllocation(hi, outputCapTokens) < neededBytes {
		hi *= 2
	}
	for lo+1 < hi {
		mid := lo + (hi-lo)/2
		if replayAllocation(mid, outputCapTokens) >= neededBytes {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}

// replayMaxOutputCapTokens is the largest known output cap, in tokens, that
// leaves an allocation of at least neededBytes in a window of windowTokens.
// Zero means only an adapter that declares no cap leaves enough, and -1 that
// no adapter with this window does.
func replayMaxOutputCapTokens(windowTokens, neededBytes int) int {
	free := replayAllocation(windowTokens, 0) - neededBytes
	if free < 0 {
		return -1
	}
	return free / types.BytesPerToken
}

// replayGateEntry is one replay the gate makes of one state.
type replayGateEntry struct {
	// Name is the entry in reports, State the directory of its script and
	// Label the label that script must carry.
	Name  string
	State string
	Label string
	// AsRecorded replays the finalizer's dispatch as the recorded one went:
	// where that one ran out of its time budget, so does the replay. Every
	// other entry is the request production plans, with every group built.
	AsRecorded bool
	// FinalizerOutputCapTokens, when positive, is the output cap the
	// finalizer's adapter declares in the replay.
	FinalizerOutputCapTokens int
	// Gates is true for an entry whose every run must meet the floor. An
	// entry that does not gate is replayed and reported all the same, and
	// Why says what it is there for.
	Gates bool
	Why   string
	// GapOver names the entry of the recorded run this scripted entry was
	// derived from, on the recorded run's own window: the difference of the
	// two is the live-over-scripted gap.
	GapOver string
}

// replayGateEntries is the gate. Recorded runs gate on the request
// production plans, with every group built; where a recorded dispatch lost a
// group to its time budget the request as recorded is replayed beside it and
// reported. Scripted states carry one recorded exploration onto windows no
// run has explored: an exploration of a window nobody has seen is what a
// gate of recorded runs alone cannot show.
var replayGateEntries = []replayGateEntry{
	{Name: "s377A", State: "s377A", Label: replayStateReal, Gates: true},
	{Name: "s377B.as_recorded", State: "s377B", Label: replayStateReal, AsRecorded: true,
		Why: "the recorded dispatch lost a group to its time budget; production plans the request with every group built, which is the entry that gates"},
	{Name: "s377B", State: "s377B", Label: replayStateReal, Gates: true},
	{Name: "s376A", State: "s376A", Label: replayStateReal, Gates: true},
	{Name: "s376B", State: "s376B", Label: replayStateReal, Gates: true},
	{Name: "s377A.output_cap_8192", State: "s377A", Label: replayStateReal, FinalizerOutputCapTokens: 8192,
		Why: "the same state under an adapter that declares an output cap, so the allocation is seen to follow the adapter; which caps a state must fit under is not decided"},
	{Name: "scrB", State: "scrB", Label: replayStateScripted, GapOver: "s377B",
		Why: "the scripted rule applied to the window of a recorded run, which measures what a live exploration adds over its script"},
	{Name: "scrW01", State: "scrW01", Label: replayStateScripted, Gates: true},
	{Name: "scrW05", State: "scrW05", Label: replayStateScripted, Gates: true},
	{Name: "scrW31", State: "scrW31", Label: replayStateScripted, Gates: true},
	{Name: "scrEvalA", State: "scrEvalA", Label: replayStateScripted, Gates: true},
}

// replayGateSelection returns the entries one process replays. An empty
// shard is all of them; "i/n" is every n-th entry starting at the i-th, so
// the n shares together are the whole list and no entry is in two.
func replayGateSelection(entries []replayGateEntry, shard string) ([]replayGateEntry, error) {
	if shard == "" {
		return entries, nil
	}
	parts := strings.Split(shard, "/")
	if len(parts) != 2 {
		return nil, fmt.Errorf("shard %q: want i/n", shard)
	}
	i, errI := strconv.Atoi(parts[0])
	n, errN := strconv.Atoi(parts[1])
	if errI != nil || errN != nil || n < 1 {
		return nil, fmt.Errorf("shard %q: want i/n with whole numbers and n >= 1", shard)
	}
	var out []replayGateEntry
	for at, entry := range entries {
		if at%n == i-1 {
			out = append(out, entry)
		}
	}
	// A share outside 1..n, or one past the end of a short list, holds
	// nothing, and a gate that replays nothing must not pass.
	if len(out) == 0 {
		return nil, fmt.Errorf("shard %q holds none of the %d entries", shard, len(entries))
	}
	return out, nil
}

// replayGateRunCount is the gate's own count: every entry it was to replay
// must have been measured the wanted number of times. An entry whose state
// is absent is measured zero times, and that is a failure like any other.
func replayGateRunCount(selected []replayGateEntry, measured map[string]int, runs int) error {
	var short []string
	for _, entry := range selected {
		if got := measured[entry.Name]; got != runs {
			short = append(short, fmt.Sprintf("%s %d of %d", entry.Name, got, runs))
		}
	}
	if len(short) > 0 {
		return fmt.Errorf("the gate measured %d of %d entries in full; short: %s", len(selected)-len(short), len(selected), strings.Join(short, ", "))
	}
	return nil
}

// replayRequestRow is one line of the byte table of a request: a part of
// it, who owns that part, and the bytes the guard counts for it.
type replayRequestRow struct {
	// Part is "message", "dynamic unit", "dynamic text outside units" or
	// "tool schema".
	Part string `json:"part"`
	// Owner is the message, the registered name of the unit, the first
	// heading of a text no unit owns, or the tool.
	Owner string `json:"owner"`
	// Form says how a unit stands in the request, see the replayUnit*
	// constants; empty for a unit carried as its producer returned it.
	Form   string `json:"form,omitempty"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256,omitempty"`
}

const (
	replayPartMessage     = "message"
	replayPartUnit        = "dynamic unit"
	replayPartOutsideUnit = "dynamic text outside units"
	replayPartTool        = "tool schema"

	replayUnitNotBuilt = "not built"
	replayUnitEmpty    = "empty"
	replayUnitShorter  = "shorter of two equivalent forms"
)

func replayUnitForm(unit agent.DynamicContextUnit) string {
	switch {
	case unit.NotBuilt:
		return replayUnitNotBuilt
	case unit.Text == "":
		return replayUnitEmpty
	case unit.Expanded != "":
		return replayUnitShorter
	}
	return ""
}

// replayOutsideName names a text of the dynamic context that no unit owns by
// its first heading, which is what tells one such text from another.
func replayOutsideName(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "#") {
			if len(line) > 80 {
				line = strings.ToValidUTF8(line[:80], "")
			}
			return line
		}
	}
	return "(no heading)"
}

// replayDynamicSpan is one stretch of the dynamic context: a unit, or text
// between units.
type replayDynamicSpan struct {
	Unit *agent.DynamicContextUnit
	Text string
}

// replayDynamicSpans cuts the dynamic context of a request into its units
// and the text between them, in order. It fails when the units, taken in the
// order the dispatch listed them, do not stand in the context one after the
// other: then the request is not what its producers returned.
func replayDynamicSpans(request agent.FinalizerRequest) ([]replayDynamicSpan, error) {
	var spans []replayDynamicSpan
	at := 0
	for i := range request.DynamicUnits {
		unit := &request.DynamicUnits[i]
		if unit.Text == "" {
			spans = append(spans, replayDynamicSpan{Unit: unit})
			continue
		}
		j := strings.Index(request.DynamicContext[at:], unit.Text)
		if j < 0 {
			return nil, fmt.Errorf("unit %s (%d bytes) does not stand in the dynamic context after the units listed before it", unit.Unit, len(unit.Text))
		}
		if j > 0 {
			spans = append(spans, replayDynamicSpan{Text: request.DynamicContext[at : at+j]})
		}
		spans = append(spans, replayDynamicSpan{Unit: unit, Text: unit.Text})
		at += j + len(unit.Text)
	}
	if at < len(request.DynamicContext) {
		spans = append(spans, replayDynamicSpan{Text: request.DynamicContext[at:]})
	}
	return spans, nil
}

// replayDynamicMessage is the index of the message that carries the dynamic
// context, -1 for a request that has none.
func replayDynamicMessage(request agent.FinalizerRequest) (int, error) {
	if request.DynamicContext == "" {
		return -1, nil
	}
	found := -1
	for i, m := range request.Messages {
		if m.Content == request.DynamicContext {
			if found >= 0 {
				return -1, fmt.Errorf("messages %d and %d both carry the dynamic context", found, i)
			}
			found = i
		}
	}
	if found < 0 {
		return -1, fmt.Errorf("no message of the request carries the dynamic context the dispatch built (%d bytes)", len(request.DynamicContext))
	}
	return found, nil
}

// replayRequestTable is the byte table of a request. Its rows add up to the
// guard's measure of the request exactly, or it is an error: a byte no row
// owns is a byte nobody answers for.
func replayRequestTable(request agent.FinalizerRequest) ([]replayRequestRow, error) {
	dynamicAt, err := replayDynamicMessage(request)
	if err != nil {
		return nil, err
	}
	var rows []replayRequestRow
	for i, m := range request.Messages {
		owner := fmt.Sprintf("message %d (%s)", i, m.Role)
		whole := llm.EstimateMessagesBytes([]llm.Message{m})
		if i != dynamicAt {
			rows = append(rows, replayRequestRow{Part: replayPartMessage, Owner: owner, Bytes: whole, SHA256: sha256Hex([]byte(m.Content))})
			continue
		}
		rows = append(rows, replayRequestRow{Part: replayPartMessage, Owner: owner + " outside its content", Bytes: whole - len(m.Content)})
		spans, err := replayDynamicSpans(request)
		if err != nil {
			return nil, err
		}
		for _, span := range spans {
			row := replayRequestRow{Part: replayPartOutsideUnit, Owner: replayOutsideName(span.Text), Bytes: len(span.Text)}
			if span.Unit != nil {
				row.Part, row.Owner, row.Form = replayPartUnit, span.Unit.Unit, replayUnitForm(*span.Unit)
			}
			if span.Text != "" {
				row.SHA256 = sha256Hex([]byte(span.Text))
			}
			rows = append(rows, row)
		}
	}
	for _, tool := range request.Tools {
		rows = append(rows, replayRequestRow{Part: replayPartTool, Owner: tool.Name, Bytes: llm.EstimateToolSchemasBytes([]llm.ToolSchema{tool}),
			SHA256: sha256Hex(append([]byte(tool.Description+"\x00"), tool.Parameters...))})
	}
	total := 0
	for _, row := range rows {
		total += row.Bytes
	}
	if total != request.ContentBytes {
		return nil, fmt.Errorf("the byte table adds up to %d bytes and the guard measured %d", total, request.ContentBytes)
	}
	return rows, nil
}

// replayVariantKey identifies the shape of a request: which parts it has, in
// which order and in which form, and nothing of their bytes. Two runs of one
// state with different keys made structurally different requests.
func replayVariantKey(rows []replayRequestRow) string {
	var b strings.Builder
	for _, row := range rows {
		fmt.Fprintf(&b, "%s\x00%s\x00%s\n", row.Part, row.Owner, row.Form)
	}
	return sha256Hex([]byte(b.String()))[:16]
}

// replayRequestDump is a request written out byte for byte, for the
// conservation properties a change of form must keep: what is compacted
// expands back, what is referred to is there, and no producer's rows change.
type replayRequestDump struct {
	Messages []llm.Message    `json:"messages"`
	Tools    []replayDumpTool `json:"tools"`
}

// replayDumpTool carries a schema as text, so the dump keeps its bytes.
type replayDumpTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  string `json:"parameters"`
}

func (d replayRequestDump) contentBytes() int {
	total := llm.EstimateMessagesBytes(d.Messages)
	for _, tool := range d.Tools {
		total += len(tool.Name) + len(tool.Description) + len(tool.Parameters)
	}
	return total
}

// replayPlannedRequest is the request as the guard measured it.
func replayPlannedRequest(request agent.FinalizerRequest) replayRequestDump {
	dump := replayRequestDump{Messages: append([]llm.Message(nil), request.Messages...)}
	for _, tool := range request.Tools {
		dump.Tools = append(dump.Tools, replayDumpTool{Name: tool.Name, Description: tool.Description, Parameters: string(tool.Parameters)})
	}
	return dump
}

// replayExpandedRequest is the same request with every unit in its longest
// form: where the request carries the shorter of two equivalent forms, the
// longer one stands in its place. It differs from the planned request in
// those units and nowhere else, so with no unit in a shorter form the two
// are the same request.
func replayExpandedRequest(request agent.FinalizerRequest) (replayRequestDump, error) {
	dump := replayPlannedRequest(request)
	dynamicAt, err := replayDynamicMessage(request)
	if err != nil || dynamicAt < 0 {
		return dump, err
	}
	spans, err := replayDynamicSpans(request)
	if err != nil {
		return dump, err
	}
	var b strings.Builder
	for _, span := range spans {
		if span.Unit != nil && span.Unit.Expanded != "" {
			b.WriteString(span.Unit.Expanded)
			continue
		}
		b.WriteString(span.Text)
	}
	dump.Messages[dynamicAt].Content = b.String()
	return dump, nil
}

// replayMinimalRequest is the same request in its smallest registered form:
// where the request carries the longer of two equivalent forms, the shorter
// one stands in its place. It differs from the planned request in those
// units and nowhere else.
func replayMinimalRequest(request agent.FinalizerRequest) (replayRequestDump, error) {
	dump := replayPlannedRequest(request)
	dynamicAt, err := replayDynamicMessage(request)
	if err != nil || dynamicAt < 0 {
		return dump, err
	}
	spans, err := replayDynamicSpans(request)
	if err != nil {
		return dump, err
	}
	var b strings.Builder
	for _, span := range spans {
		if span.Unit != nil && span.Unit.Shorter != "" {
			b.WriteString(span.Unit.Shorter)
			continue
		}
		b.WriteString(span.Text)
	}
	dump.Messages[dynamicAt].Content = b.String()
	return dump, nil
}

// replayProducerRows lists what one producer put into a request, row by row.
// No producer declares typed rows yet, so a row is a line of the unit's text:
// joined by newlines the rows are the unit, byte for byte.
type replayProducerRows struct {
	Producer string   `json:"producer"`
	Form     string   `json:"form,omitempty"`
	Rows     []string `json:"rows"`
	// ExpandedRows is set for a unit carried in the shorter of two forms: the
	// rows of the longer one.
	ExpandedRows []string `json:"expanded_rows,omitempty"`
}

func replayProducerRowListing(request agent.FinalizerRequest) []replayProducerRows {
	var out []replayProducerRows
	for _, unit := range request.DynamicUnits {
		if unit.Text == "" {
			continue
		}
		listing := replayProducerRows{Producer: unit.Unit, Form: replayUnitForm(unit), Rows: strings.Split(unit.Text, "\n")}
		if unit.Expanded != "" {
			listing.ExpandedRows = strings.Split(unit.Expanded, "\n")
		}
		out = append(out, listing)
	}
	return out
}

// replayRowsMissing counts the rows of want that have no counterpart in got,
// each row of got standing for one row of want at most.
func replayRowsMissing(want, got []string) int {
	have := map[string]int{}
	for _, row := range got {
		have[row]++
	}
	missing := 0
	for _, row := range want {
		if have[row] > 0 {
			have[row]--
			continue
		}
		missing++
	}
	return missing
}

// replayGateReceipt is what the gate reads of a dispatch's byte receipt.
type replayGateReceipt struct {
	WindowBytes        int  `json:"window_derived_bytes"`
	SafetyReserveBytes int  `json:"safety_reserve_bytes"`
	OutputKnown        bool `json:"output_known"`
	OutputReserveBytes *int `json:"output_reserve_bytes"`
	AllocationBytes    int  `json:"request_allocation_bytes"`
	EquivalentGroups   int  `json:"equivalent_groups_compacted"`
	EquivalentSaved    int  `json:"equivalent_bytes_saved"`
	GroupsNotExecuted  int  `json:"dynamic_groups_not_executed"`

	WindowTokens        *int `json:"window_tokens"`
	OutputTokens        *int `json:"output_tokens"`
	BytesPerToken       *int `json:"bytes_per_token"`
	SchemaBytes         int  `json:"schema_bytes"`
	PlannedSchemaBytes  *int `json:"planned_schema_bytes"`
	PlannedRequestBytes *int `json:"planned_request_bytes"`
	GuardRequestBytes   *int `json:"guard_request_bytes"`
	GuardSchemaBytes    *int `json:"guard_schema_bytes"`
	PostPlanBytes       *int `json:"post_plan_bytes"`
	WireBodyBytes       *int `json:"wire_body_bytes"`
	MinimalRequestBytes *int `json:"minimal_request_bytes"`
	FloorBytes          *int `json:"floor_bytes"`
	HeadroomBytes       *int `json:"headroom_bytes"`
}

// replayGateRun is everything the gate measures of one replay.
type replayGateRun struct {
	Entry        string `json:"entry"`
	State        string `json:"state"`
	Label        string `json:"label"`
	Gates        bool   `json:"gates"`
	Run          int    `json:"run"`
	RunDirectory string `json:"run_directory"`

	// The adapter in use and the allocation the dispatch planned from it.
	WindowTokens    int `json:"adapter_window_tokens"`
	OutputCapTokens int `json:"adapter_output_cap_tokens"`
	AllocationBytes int `json:"allocation_bytes"`

	// ContentBytes is the guard's measure, WireBodyBytes the body the chat
	// adapter writes for the same request, and RecordedWireBodyBytes the body
	// the recorded run sent, zero when it sent none or the state is scripted.
	ContentBytes          int    `json:"guard_content_bytes"`
	Refused               bool   `json:"refused"`
	WireBodyBytes         int    `json:"wire_body_bytes"`
	WireToolChoice        string `json:"wire_tool_choice"`
	RecordedWireBodyBytes int    `json:"recorded_wire_body_bytes,omitempty"`

	// MinimalContentBytes is the request with every unit that registered a
	// shorter equivalent form in it, as the minimal dump measures it, and
	// MinimalMarginBytes the allocation less that: the margin the floor is
	// held to. ReceiptFloorBytes is the floor the dispatch stated.
	MinimalContentBytes    int `json:"minimal_request_content_bytes"`
	MinimalMarginBytes     int `json:"minimal_margin_bytes"`
	ReceiptFloorBytes      int `json:"receipt_floor_bytes"`
	UnitsWithShorterUnused int `json:"units_with_a_shorter_form_unused"`

	// What the dispatch planned for its first request, and whether the
	// guard measured that request (I1) with the tool schema the plan charged
	// (I2), as the receipt states them.
	PlannedRequestBytes    int  `json:"planned_request_bytes"`
	PostPlanBytes          int  `json:"post_plan_bytes"`
	ReceiptSchemaBytes     int  `json:"receipt_schema_bytes"`
	PlannedSchemaBytes     int  `json:"planned_schema_bytes"`
	GuardSchemaBytes       int  `json:"guard_schema_bytes"`
	PlannedIsGuarded       bool `json:"planned_equals_guard"`
	ChargedSchemaIsGuarded bool `json:"planned_schema_equals_guard_schema"`

	MarginBytes int  `json:"margin_bytes"`
	FloorBytes  int  `json:"floor_bytes"`
	MeetsFloor  bool `json:"meets_floor"`

	// What the request as this run built it would need. A dispatch given
	// less plans within less, so these are figures for this request, not
	// limits of the state.
	MinWindowTokensToBeSent      int `json:"min_window_tokens_to_be_sent"`
	MinWindowTokensForFloor      int `json:"min_window_tokens_for_floor"`
	MaxOutputCapTokensToBeSent   int `json:"max_output_cap_tokens_to_be_sent"`
	MaxOutputCapTokensForFloor   int `json:"max_output_cap_tokens_for_floor"`
	NeededAllocationBytesFloor   int `json:"needed_allocation_bytes_for_floor"`
	UnitsBuilt                   int `json:"units_with_text"`
	UnitsNotBuilt                int `json:"units_not_built"`
	UnitsInShorterForm           int `json:"units_in_shorter_form"`
	DynamicBytes                 int `json:"dynamic_context_bytes"`
	DynamicBytesOutsideUnits     int `json:"dynamic_bytes_outside_units"`
	ToolSchemaBytes              int `json:"tool_schema_bytes"`
	ExpandedContentBytes         int `json:"expanded_request_content_bytes"`
	ExpandedRowsMissingInPlanned int `json:"expanded_rows_without_counterpart_in_planned"`

	// UnshownIdentities are the identities the request's answer schema
	// accepts that none of its messages shows (closure over messages and
	// schema, R-378-4 ruling 11(ii)); reported for every run.
	UnshownIdentities []agent.AnswerRequestUnshownIdentity `json:"unshown_schema_identities"`
	// MeasurementTables is the §391 B2 check: every trace_query observation id
	// the request names whose record carries a measurement table is offered
	// by its answer schema or maps to an offered selector; ShownNotOffered
	// lists those that are neither. Reported for every run.
	MeasurementTables agent.AnswerRequestMeasurementTables `json:"measurement_tables"`
	// CallCapacityStamps is the §391 B2 check of the call-level truncation
	// fact: every capacity-truncated call the request names has the fact on a
	// line that names it (NamedNotVisible lists those that do not). Reported
	// for every run.
	CallCapacityStamps agent.AnswerRequestCallCapacityStamps `json:"call_capacity_stamps"`

	VariantKey     string `json:"variant_key"`
	PlannedSHA256  string `json:"planned_request_sha256"`
	ExpandedSHA256 string `json:"expanded_request_sha256"`
	MaskedSHA256   string `json:"planned_request_sha256_after_masks"`
	// MaskedSortedSHA256 is taken over the masked request with its lines and
	// the elements of its schemas sorted: two runs that agree here and differ
	// above carry the same rows in another order.
	MaskedSortedSHA256 string `json:"planned_request_sha256_after_masks_sorted"`

	FinalizerBuildSeconds float64 `json:"finalizer_first_request_build_seconds"`
	ReplaySeconds         float64 `json:"replay_seconds"`

	Receipt json.RawMessage    `json:"receipt"`
	Table   []replayRequestRow `json:"table"`

	planned, expanded, minimal replayRequestDump
	rows                       []replayProducerRows
}

func replayCapText(tokens int) string {
	switch {
	case tokens < 0:
		return "no output cap fits"
	case tokens == 0:
		return "only an undeclared output cap fits"
	}
	return "output cap<=" + strconv.Itoa(tokens)
}

// line is the run as one report line. A scripted state says so in every
// line that reports it.
func (r replayGateRun) line(runs int) string {
	verdict := "reported"
	if r.Gates {
		verdict = "MEETS the floor"
		if !r.MeetsFloor {
			verdict = "BELOW the floor"
		}
	}
	outputCap := "undeclared"
	if r.OutputCapTokens > 0 {
		outputCap = strconv.Itoa(r.OutputCapTokens)
	}
	sent := "sent"
	if r.Refused {
		sent = "refused"
	}
	return fmt.Sprintf("[%s] %s run %d/%d: adapter window=%d tokens output cap=%s allocation=%d | guard content=%d (%s) wire body=%d smallest form=%d | margin=%d smallest form margin=%d floor=%d %s | to be sent: window>=%d tokens (at this window: %s); for the floor: window>=%d tokens (at this window: %s) | unshown schema identities=%d shown-not-offered tables=%d named twins=%d truncated calls named without the fact=%d | variant=%s masked=%s sorted=%s | built in %.1fs (replay %.1fs)",
		r.Label, r.Entry, r.Run, runs, r.WindowTokens, outputCap, r.AllocationBytes, r.ContentBytes, sent, r.WireBodyBytes, r.MinimalContentBytes,
		r.MarginBytes, r.MinimalMarginBytes, r.FloorBytes, verdict, r.MinWindowTokensToBeSent, replayCapText(r.MaxOutputCapTokensToBeSent),
		r.MinWindowTokensForFloor, replayCapText(r.MaxOutputCapTokensForFloor), len(r.UnshownIdentities), len(r.MeasurementTables.ShownNotOffered), len(r.MeasurementTables.NamedTwins), len(r.CallCapacityStamps.NamedNotVisible), r.VariantKey, r.MaskedSHA256[:12], r.MaskedSortedSHA256[:12],
		r.FinalizerBuildSeconds, r.ReplaySeconds)
}

// replayGateMeasure turns the outcome of one replay into the gate's
// measurements. It fails when the replay did not reach a finalizer request,
// and when any of its own accounts does not close: the allocation is not the
// adapter's, the table does not add up, or the dumps are not related as the
// receipt says.
func replayGateMeasure(entry replayGateEntry, state *replayState, out replayOutcome, side replayMaskSide, floor replayGateFloorRule) (replayGateRun, error) {
	run := replayGateRun{Entry: entry.Name, State: state.Name, Label: state.Label, Gates: entry.Gates,
		WindowTokens: state.Run.ContextWindowTokens, OutputCapTokens: state.Run.MaxOutputTokens,
		RecordedWireBodyBytes: state.RecordedFirstRequest.WireBodyBytes}
	if entry.FinalizerOutputCapTokens > 0 {
		run.OutputCapTokens = entry.FinalizerOutputCapTokens
	}
	if out.Divergence != nil {
		return run, out.Divergence
	}
	if out.FinalizerRequest == nil {
		return run, fmt.Errorf("the replay reached no finalizer request (ended=%v): %v", out.Ended, out.RunErr)
	}
	request := *out.FinalizerRequest
	scripted := state.Label == replayStateScripted

	run.AllocationBytes, run.ContentBytes, run.Refused, run.Receipt = request.AllocationBytes, request.ContentBytes, request.Refused, request.Receipt
	if want := replayAllocation(run.WindowTokens, run.OutputCapTokens); want != run.AllocationBytes {
		return run, fmt.Errorf("the dispatch planned an allocation of %d bytes for an adapter with a window of %d tokens and an output cap of %d; the gate's arithmetic gives %d, so its window and output-cap figures would be wrong",
			run.AllocationBytes, run.WindowTokens, run.OutputCapTokens, want)
	}
	var receipt replayGateReceipt
	if err := json.Unmarshal(request.Receipt, &receipt); err != nil {
		return run, fmt.Errorf("receipt: %w", err)
	}
	if receipt.AllocationBytes != run.AllocationBytes || receipt.WindowBytes != run.WindowTokens*types.BytesPerToken || receipt.OutputKnown != (run.OutputCapTokens > 0) {
		return run, fmt.Errorf("the receipt (%s) does not state the sizing of the adapter in use: window %d tokens, output cap %d, allocation %d", request.Receipt, run.WindowTokens, run.OutputCapTokens, run.AllocationBytes)
	}
	if receipt.WindowTokens == nil || *receipt.WindowTokens != run.WindowTokens || receipt.OutputTokens == nil || *receipt.OutputTokens != run.OutputCapTokens ||
		receipt.BytesPerToken == nil || *receipt.BytesPerToken != types.BytesPerToken {
		return run, fmt.Errorf("the receipt (%s) does not name the sizing it was computed from: window %d tokens, output cap %d", request.Receipt, run.WindowTokens, run.OutputCapTokens)
	}
	// The receipt is closed at the guard that measured this request.
	if receipt.PlannedRequestBytes == nil || receipt.GuardRequestBytes == nil || receipt.GuardSchemaBytes == nil || receipt.PostPlanBytes == nil ||
		*receipt.GuardRequestBytes != run.ContentBytes || *receipt.GuardRequestBytes-*receipt.PlannedRequestBytes != *receipt.PostPlanBytes ||
		*receipt.GuardSchemaBytes != llm.EstimateToolSchemasBytes(request.Tools) {
		return run, fmt.Errorf("the receipt (%s) is not closed on the request its guard measured (%d bytes)", request.Receipt, run.ContentBytes)
	}
	run.PlannedRequestBytes, run.PostPlanBytes = *receipt.PlannedRequestBytes, *receipt.PostPlanBytes
	if receipt.PlannedSchemaBytes == nil {
		return run, fmt.Errorf("the receipt (%s) does not state the schema of the request the plan chose", request.Receipt)
	}
	run.ReceiptSchemaBytes, run.PlannedSchemaBytes, run.GuardSchemaBytes = receipt.SchemaBytes, *receipt.PlannedSchemaBytes, *receipt.GuardSchemaBytes
	run.PlannedIsGuarded, run.ChargedSchemaIsGuarded = run.PostPlanBytes == 0, run.PlannedSchemaBytes == run.GuardSchemaBytes
	run.MarginBytes = run.AllocationBytes - run.ContentBytes
	if run.Refused != (run.MarginBytes < 0) {
		return run, fmt.Errorf("the guard refused=%v a request of %d bytes against an allocation of %d", run.Refused, run.ContentBytes, run.AllocationBytes)
	}
	run.FloorBytes = floor.bytes(run.AllocationBytes, scripted)
	// The floor is held by the request in its smallest registered form.
	minimal, err := replayMinimalRequest(request)
	if err != nil {
		return run, err
	}
	run.minimal = minimal
	run.MinimalContentBytes = minimal.contentBytes()
	run.MinimalMarginBytes = run.AllocationBytes - run.MinimalContentBytes
	run.MeetsFloor = run.MinimalMarginBytes >= run.FloorBytes
	for _, unit := range request.DynamicUnits {
		if unit.Shorter != "" {
			run.UnitsWithShorterUnused++
		}
	}
	if receipt.MinimalRequestBytes == nil || receipt.FloorBytes == nil || receipt.HeadroomBytes == nil ||
		*receipt.PlannedRequestBytes-*receipt.MinimalRequestBytes != run.ContentBytes-run.MinimalContentBytes ||
		*receipt.HeadroomBytes != run.AllocationBytes-*receipt.MinimalRequestBytes {
		return run, fmt.Errorf("the receipt (%s) does not state the smallest form the minimal dump measures (%d bytes, %d less than the request)", request.Receipt, run.MinimalContentBytes, run.ContentBytes-run.MinimalContentBytes)
	}
	// The dispatch states the gate's own floor: one rule, written twice.
	run.ReceiptFloorBytes = *receipt.FloorBytes
	if want := replayGateFloor.bytes(run.AllocationBytes, false); run.ReceiptFloorBytes != want {
		return run, fmt.Errorf("the receipt states a floor of %d bytes and the gate's floor is %d for an allocation of %d", run.ReceiptFloorBytes, want, run.AllocationBytes)
	}

	run.NeededAllocationBytesFloor = floor.neededAllocation(run.MinimalContentBytes, scripted)
	run.MinWindowTokensToBeSent = replayMinWindowTokens(run.ContentBytes, run.OutputCapTokens)
	run.MinWindowTokensForFloor = replayMinWindowTokens(run.NeededAllocationBytesFloor, run.OutputCapTokens)
	run.MaxOutputCapTokensToBeSent = replayMaxOutputCapTokens(run.WindowTokens, run.ContentBytes)
	run.MaxOutputCapTokensForFloor = replayMaxOutputCapTokens(run.WindowTokens, run.NeededAllocationBytesFloor)

	table, err := replayRequestTable(request)
	if err != nil {
		return run, err
	}
	run.Table, run.VariantKey = table, replayVariantKey(table)
	for _, row := range table {
		switch row.Part {
		case replayPartUnit:
			switch row.Form {
			case replayUnitNotBuilt:
				run.UnitsNotBuilt++
			case replayUnitEmpty:
			case replayUnitShorter:
				run.UnitsInShorterForm++
				run.UnitsBuilt++
			default:
				run.UnitsBuilt++
			}
		case replayPartOutsideUnit:
			run.DynamicBytesOutsideUnits += row.Bytes
		case replayPartTool:
			run.ToolSchemaBytes += row.Bytes
		}
	}
	run.DynamicBytes = len(request.DynamicContext)

	// The request a refused dispatch built reaches no adapter, so the tool
	// choice of its body is written by rule; a request that was sent shows
	// whether the rule holds.
	run.WireToolChoice = replayFinalizerFirstToolChoice
	if !request.Refused && out.FinalizerToolChoice != replayFinalizerFirstToolChoice {
		return run, fmt.Errorf("the first request was sent with tool choice %q; the gate writes the body of a refused one with %q", out.FinalizerToolChoice, replayFinalizerFirstToolChoice)
	}
	body, err := replayWireBody(replayWireRequest{Model: state.Run.Model, Stream: state.Run.Stream, OutputCapTokens: run.OutputCapTokens, ToolChoice: run.WireToolChoice}, request.Messages, request.Tools)
	if err != nil {
		return run, fmt.Errorf("wire body: %w", err)
	}
	run.WireBodyBytes = len(body)
	// The dispatch sized the body of a request it sends with the adapter's
	// own marshal; a refused request is marshalled by no one.
	if run.Refused != (receipt.WireBodyBytes == nil) || receipt.WireBodyBytes != nil && *receipt.WireBodyBytes != run.WireBodyBytes {
		return run, fmt.Errorf("the receipt states a wire body of %v bytes for a request refused=%v whose body the adapter writes in %d bytes", receipt.WireBodyBytes, run.Refused, run.WireBodyBytes)
	}

	// The two requests a change of form is checked between. Today the only
	// unit that has two forms is one the dispatch may carry in the shorter of
	// them, and the receipt says how many it did and what that saved: the
	// expanded request is longer than the planned one by exactly that, and
	// the same request when the receipt reports none.
	run.planned = replayPlannedRequest(request)
	if run.expanded, err = replayExpandedRequest(request); err != nil {
		return run, err
	}
	run.rows = replayProducerRowListing(request)
	run.UnshownIdentities = agent.AnswerRequestIdentityClosure(request.Messages, request.Tools)
	run.MeasurementTables = request.MeasurementTables
	run.CallCapacityStamps = request.CallCapacityStamps
	if got := run.planned.contentBytes(); got != run.ContentBytes {
		return run, fmt.Errorf("the planned request written out measures %d bytes and the guard measured %d", got, run.ContentBytes)
	}
	run.ExpandedContentBytes = run.expanded.contentBytes()
	plannedBody, err := json.Marshal(run.planned)
	if err != nil {
		return run, err
	}
	expandedBody, err := json.Marshal(run.expanded)
	if err != nil {
		return run, err
	}
	run.PlannedSHA256, run.ExpandedSHA256 = sha256Hex(plannedBody), sha256Hex(expandedBody)
	if run.UnitsInShorterForm != receipt.EquivalentGroups || run.ExpandedContentBytes-run.ContentBytes != receipt.EquivalentSaved {
		return run, fmt.Errorf("the request carries %d unit(s) in a shorter form and its expanded form is %d bytes longer; the receipt reports %d and %d",
			run.UnitsInShorterForm, run.ExpandedContentBytes-run.ContentBytes, receipt.EquivalentGroups, receipt.EquivalentSaved)
	}
	if (run.PlannedSHA256 == run.ExpandedSHA256) != (run.UnitsInShorterForm == 0) {
		return run, fmt.Errorf("planned and expanded request equal=%v with %d unit(s) in a shorter form", run.PlannedSHA256 == run.ExpandedSHA256, run.UnitsInShorterForm)
	}
	if run.UnitsNotBuilt != receipt.GroupsNotExecuted {
		return run, fmt.Errorf("%d unit(s) were not built and the receipt reports %d", run.UnitsNotBuilt, receipt.GroupsNotExecuted)
	}
	if !entry.AsRecorded && run.UnitsNotBuilt > 0 {
		return run, fmt.Errorf("the entry is the request with every group built and %d unit(s) were not", run.UnitsNotBuilt)
	}
	for _, listing := range run.rows {
		run.ExpandedRowsMissingInPlanned += replayRowsMissing(listing.ExpandedRows, listing.Rows)
	}

	run.MaskedSHA256, run.MaskedSortedSHA256 = replayMaskedDigests(run.planned, side)
	run.FinalizerBuildSeconds = out.FinalizerBuild.Seconds()
	return run, nil
}

// replayMaskedDigests are two digests of a request that two runs of one
// state can share: one over the request with the fields replayMasks names
// masked, and one over the same text with its lines, and the elements its
// schemas are made of, sorted.
func replayMaskedDigests(dump replayRequestDump, side replayMaskSide) (masked, sorted string) {
	mask := func(text string) string {
		out := []byte(text)
		for _, m := range replayMasks() {
			out, _, _ = m.Apply(out, side)
		}
		return string(out)
	}
	var whole strings.Builder
	var pieces []string
	for _, m := range dump.Messages {
		text := mask(m.Content)
		fmt.Fprintf(&whole, "%s\x00%s\x00", m.Role, text)
		pieces = append(pieces, strings.Split(text, "\n")...)
	}
	for _, tool := range dump.Tools {
		text := mask(tool.Description + "\x00" + tool.Parameters)
		fmt.Fprintf(&whole, "%s\x00%s\x00", tool.Name, text)
		pieces = append(pieces, strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(",[]{}", r) })...)
	}
	sort.Strings(pieces)
	return sha256Hex([]byte(whole.String())), sha256Hex([]byte(strings.Join(pieces, "\n")))
}

// replayGateFailures are the reasons the gate is red: every run of a gating
// entry that keeps less than the floor free.
func replayGateFailures(runs []replayGateRun, perState int) []string {
	var out []string
	for _, run := range runs {
		if run.Gates && !run.MeetsFloor {
			out = append(out, run.line(perState))
		}
	}
	return out
}

// replayGateSpread says in one line how the runs of one entry differ: the
// span of their sizes, how many structurally different requests they made
// (variant keys), and how many requests differ once the fields that name the
// run are masked. One build does not always make the same request of one
// state, and every variant is a request a user can get.
func replayGateSpread(runs []replayGateRun) string {
	least, most := runs[0].ContentBytes, runs[0].ContentBytes
	keys, masked := map[string]bool{}, map[string]bool{}
	for _, run := range runs {
		least, most = min(least, run.ContentBytes), max(most, run.ContentBytes)
		keys[run.VariantKey], masked[run.MaskedSHA256] = true, true
	}
	names := make([]string, 0, len(keys))
	for key := range keys {
		names = append(names, key)
	}
	sort.Strings(names)
	return fmt.Sprintf("[%s] %s: %d run(s), guard content %d..%d bytes (spread %d), %d structural variant(s) (%s), %d distinct request(s) after masks",
		runs[0].Label, runs[0].Entry, len(runs), least, most, most-least, len(keys), strings.Join(names, ", "), len(masked))
}

// replayGateEntryState checks that a loaded state is what the entry lists:
// a script under the name of a recording would gate with the wrong floor.
func replayGateEntryState(entry replayGateEntry, state *replayState) error {
	if state.Label != entry.Label {
		return fmt.Errorf("state %s is labelled %q and the gate lists it as %q", entry.State, state.Label, entry.Label)
	}
	return nil
}

// replayGateGapCheck compares the gap two entries measured with the gap the
// floor holds for scripted states. Two runs of one state do not make the
// same request to the byte, so the two entries are compared at both ends:
// the widest gap is reported, and the gate fails when even the narrowest one
// is above what the floor holds, which the spread between runs of one state
// cannot explain.
func replayGateGapCheck(tolerance int, entry replayGateEntry, live, scripted []replayGateRun) (line string, failed bool) {
	if len(live) == 0 || len(scripted) == 0 {
		return fmt.Sprintf("live-over-scripted gap: %s and %s were not both measured in this process, so the %d bytes the gap was measured at are not checked here", entry.GapOver, entry.Name, tolerance), false
	}
	widest, narrowest := replayGateGap(live, scripted)
	return fmt.Sprintf("live-over-scripted gap: the largest request of %s less the smallest of %s is %d bytes, the smallest less the largest %d; the gap was measured at %d",
		entry.GapOver, entry.Name, widest, narrowest, tolerance), narrowest > tolerance
}

// replayGateGap is the live-over-scripted gap two entries measured, at both
// ends: the largest request of the recorded run less the smallest of the
// script on the same window, and the smallest less the largest.
func replayGateGap(live, scripted []replayGateRun) (widest, narrowest int) {
	span := func(runs []replayGateRun) (least, most int) {
		for i, run := range runs {
			if i == 0 || run.ContentBytes < least {
				least = run.ContentBytes
			}
			if i == 0 || run.ContentBytes > most {
				most = run.ContentBytes
			}
		}
		return least, most
	}
	liveLeast, liveMost := span(live)
	scriptedLeast, scriptedMost := span(scripted)
	return liveMost - scriptedLeast, liveLeast - scriptedMost
}

// replayGateWriteRun writes what one replay measured into dir: the request
// as planned, expanded and in its smallest registered form (the form the
// floor verdict reads), the producers' rows, the replay's log when given
// (it names every result a tool stored, by digest, which is where two runs
// of one state start to differ), and last the measurements, so that their
// file is there only when the others are whole.
func replayGateWriteRun(dir string, run replayGateRun, log []byte) error {
	files := map[string]any{"planned": run.planned, "expanded": run.expanded, "minimal": run.minimal, "producer_rows": run.rows, "": run}
	for _, name := range []string{"planned", "expanded", "minimal", "producer_rows", ""} {
		body, err := json.Marshal(files[name])
		if err != nil {
			return err
		}
		if err := os.WriteFile(replayGateRunFile(dir, run.Run, name), body, 0o644); err != nil {
			return err
		}
		if name == "producer_rows" && log != nil {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("run%d.replay.log", run.Run)), log, 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

func replayGateRunFile(dir string, n int, kind string) string {
	if kind == "" {
		return filepath.Join(dir, fmt.Sprintf("run%d.json", n))
	}
	return filepath.Join(dir, fmt.Sprintf("run%d.%s.json", n, kind))
}

// replayGateReadRun reads the measurements a replay process left for run n
// of entry. Measurements of another entry or run are not this run's.
func replayGateReadRun(dir string, entry replayGateEntry, n int) (replayGateRun, error) {
	var run replayGateRun
	body, err := os.ReadFile(replayGateRunFile(dir, n, ""))
	if err != nil {
		return run, err
	}
	if err := json.Unmarshal(body, &run); err != nil {
		return run, err
	}
	if run.Entry != entry.Name || run.Run != n {
		return run, fmt.Errorf("%s holds run %d of %s, want run %d of %s", replayGateRunFile(dir, n, ""), run.Run, run.Entry, n, entry.Name)
	}
	return run, nil
}

// replayGateRunInOwnProcess makes one replay of entry in a process of its
// own, as a command-line run is one, and returns what it measured. A process
// keeps what it learned of a capture when it first read it, and a later read
// in the same process reports other line counts and caveats than the first;
// replays that shared a process would measure the first run of a user only
// once.
//
// program is the test binary the gate itself runs in. Measurements a process
// of an earlier gate left under the same number are removed first: only what
// this process writes is this run.
func replayGateRunInOwnProcess(program string, entry replayGateEntry, n int, runDir, outDir string) (replayGateRun, error) {
	if err := os.Remove(replayGateRunFile(outDir, n, "")); err != nil && !os.IsNotExist(err) {
		return replayGateRun{}, err
	}
	cmd := exec.Command(program, "-test.run=^TestFinalizerFirstRequestGateRun$", "-test.count=1", "-test.v", "-test.timeout=180m")
	cmd.Env = append(os.Environ(), replayGateChildEnv(entry, n, runDir, outDir)...)
	output, runErr := cmd.CombinedOutput()
	processLog := filepath.Join(outDir, fmt.Sprintf("run%d.process.log", n))
	if err := os.WriteFile(processLog, output, 0o644); err != nil {
		return replayGateRun{}, err
	}
	if runErr != nil {
		return replayGateRun{}, fmt.Errorf("%s run %d: the replay process failed (%v); its output is in %s and ends:\n%s", entry.Name, n, runErr, processLog, replayTail(string(output), replayGateTailBytes))
	}
	run, err := replayGateReadRun(outDir, entry, n)
	if err != nil {
		return run, fmt.Errorf("%s run %d: the replay process left no measurements: %w", entry.Name, n, err)
	}
	return run, nil
}

// replayGateTailBytes is how much of a failed replay process's output the
// gate repeats in its own; the whole of it is in the process log.
const replayGateTailBytes = 4000

// replayTail is the end of text, at most limit bytes of it, cut at a line
// where one starts within them.
func replayTail(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	tail := strings.ToValidUTF8(text[len(text)-limit:], "")
	if at := strings.IndexByte(tail, '\n'); at >= 0 {
		tail = tail[at+1:]
	}
	return tail
}

// replayGateChild is what the gate tells the process it starts for one
// replay.
type replayGateChild struct {
	Entry                               replayGateEntry
	Run                                 int
	StatesDir, WorkBase, OutDir, RunDir string
}

// replayGateChildEnv is how the gate tells it: the settings added to its own
// environment, which already names the states and the work base.
func replayGateChildEnv(entry replayGateEntry, n int, runDir, outDir string) []string {
	return []string{replayGateEntryEnv + "=" + entry.Name, replayGateRunEnv + "=" + strconv.Itoa(n), replayGateOutEnv + "=" + outDir, replayRunDirEnv + "=" + runDir}
}

// replayGateChildFromEnv reads it from the environment. started is false in
// a process the gate did not start; a process it did start with anything
// missing or unknown is an error, never a replay of something else.
func replayGateChildFromEnv(getenv func(string) string) (child replayGateChild, started bool, err error) {
	name := getenv(replayGateEntryEnv)
	if name == "" {
		return child, false, nil
	}
	found := false
	for _, entry := range replayGateEntries {
		if entry.Name == name {
			child.Entry, found = entry, true
		}
	}
	if !found {
		return child, true, fmt.Errorf("%s=%s is no entry of the gate", replayGateEntryEnv, name)
	}
	// Runs are numbered from one, and what is no number reads as zero.
	if child.Run, _ = strconv.Atoi(getenv(replayGateRunEnv)); child.Run < 1 {
		return child, true, fmt.Errorf("%s=%q is no run number", replayGateRunEnv, getenv(replayGateRunEnv))
	}
	child.StatesDir, child.WorkBase, child.OutDir, child.RunDir = getenv(replayGateStatesEnv), getenv(replayWorkBaseEnv), getenv(replayGateOutEnv), getenv(replayRunDirEnv)
	if child.StatesDir == "" || child.WorkBase == "" || child.OutDir == "" {
		return child, true, fmt.Errorf("%s, %s and %s must all be set for a replay of the gate", replayGateStatesEnv, replayWorkBaseEnv, replayGateOutEnv)
	}
	return child, true, nil
}

// TestFinalizerFirstRequestGateRun is the process the gate starts for each
// replay: one run of one entry, measured and written out for the gate.
func TestFinalizerFirstRequestGateRun(t *testing.T) {
	child, started, err := replayGateChildFromEnv(os.Getenv)
	if !started {
		t.Skipf("%s is not set: this is the process the first-request gate starts for each of its replays", replayGateEntryEnv)
	}
	if err != nil {
		t.Fatal(err)
	}
	entry, n := child.Entry, child.Run
	state, err := loadReplayState(filepath.Join(child.StatesDir, entry.State))
	if err != nil {
		t.Fatal(err)
	}
	if err := replayGateEntryState(entry, state); err != nil {
		t.Fatal(err)
	}
	capture, err := replayPinnedCapture(state)
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := replayRepoRoot(t)
	layout, err := newReplayLayout(child.WorkBase, state, child.RunDir)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(layout.Root)
	if err := seedReplayRepo(filepath.Join(repoRoot, state.Run.RepoFixture), layout.Repo, state.Run.Branch); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	out := runReplay(t, state, replayInputs{CapturePath: capture, Layout: layout,
		EveryGroupBuilt: !entry.AsRecorded, FinalizerOutputCapTokens: entry.FinalizerOutputCapTokens})
	elapsed := time.Since(began)
	run, err := replayGateMeasure(entry, state, out, replayMaskSide{RecordedRoot: layout.RecordedRoot, ReplayRoot: layout.Root}, replayGateFloor)
	if err != nil {
		t.Fatalf("[%s] %s run %d: %v", state.Label, entry.Name, n, err)
	}
	run.Run, run.RunDirectory, run.ReplaySeconds = n, layout.Root, elapsed.Seconds()
	if err := replayGateWriteRun(child.OutDir, run, out.Log); err != nil {
		t.Fatal(err)
	}
	t.Log(run.line(replayGateRunsPerState))
}

// replayGateRunner makes run n of an entry, in the run directory of the
// given name when one is given, writes it out into outDir and returns what
// it measured.
type replayGateRunner func(entry replayGateEntry, n int, runDir, outDir string) (replayGateRun, error)

// replayGatePlan is one pass of the gate over a list of entries.
type replayGatePlan struct {
	Entries   []replayGateEntry
	StatesDir string
	// ReportDir, when set, receives one directory per entry; otherwise each
	// entry is written to a directory TempDir returns.
	ReportDir string
	TempDir   func() string
	// RunDir pins the name of the run directory; empty lets the first replay
	// of an entry choose it.
	RunDir string
	Runs   int
	Floor  replayGateFloorRule
	Replay replayGateRunner
	// Logf receives every report line as it is known.
	Logf func(format string, args ...any)
}

// replayGate replays every entry of the plan the wanted number of times and
// returns the reasons the gate is red: a state that is absent, does not load
// or is listed under another label, a replay that failed, an entry measured
// fewer times than wanted, a gating run below the floor, and a floor that
// holds less than the gap measured. No reason is a green gate.
func replayGate(plan replayGatePlan) (failures []string) {
	fail := func(format string, args ...any) {
		failures = append(failures, fmt.Sprintf(format, args...))
	}
	measured := map[string]int{}
	byEntry := map[string][]replayGateRun{}
	for _, entry := range plan.Entries {
		state, err := loadReplayState(filepath.Join(plan.StatesDir, entry.State))
		if err == nil {
			err = replayGateEntryState(entry, state)
		}
		if err != nil {
			fail("%s: %v", entry.Name, err)
			continue
		}
		entryDir := ""
		if plan.ReportDir != "" {
			entryDir = filepath.Join(plan.ReportDir, entry.Name)
			if err := os.MkdirAll(entryDir, 0o755); err != nil {
				fail("%s: %v", entry.Name, err)
				continue
			}
		} else {
			entryDir = plan.TempDir()
		}
		// Every run of an entry is made in a directory of one name, so what
		// differs between two runs is the product's doing.
		runDir := plan.RunDir
		var runs []replayGateRun
		seen := map[string]bool{}
		for n := 1; n <= plan.Runs; n++ {
			run, err := plan.Replay(entry, n, runDir, entryDir)
			if err != nil {
				fail("%v", err)
				continue
			}
			runDir = filepath.Base(run.RunDirectory)
			runs = append(runs, run)
			plan.Logf("%s", run.line(plan.Runs))
			// A request is kept written out once per distinct content.
			if seen[run.PlannedSHA256] {
				for _, kind := range []string{"planned", "expanded", "producer_rows"} {
					_ = os.Remove(replayGateRunFile(entryDir, n, kind))
				}
			}
			seen[run.PlannedSHA256] = true
		}
		measured[entry.Name] = len(runs)
		byEntry[entry.Name] = runs
		body, err := json.MarshalIndent(struct {
			Entry    replayGateEntry           `json:"entry"`
			Floor    replayGateFloorRule       `json:"floor_rule"`
			Scripted *replayScriptedDerivation `json:"scripted,omitempty"`
			Runs     []replayGateRun           `json:"runs"`
		}{entry, plan.Floor, state.Scripted, runs}, "", " ")
		if err == nil {
			err = os.WriteFile(filepath.Join(entryDir, "runs.json"), append(body, '\n'), 0o644)
		}
		if err != nil {
			fail("%s: %v", entry.Name, err)
		}
		if len(runs) > 0 {
			plan.Logf("%s", replayGateSpread(runs))
		}
		failures = append(failures, replayGateFailures(runs, plan.Runs)...)
	}

	if err := replayGateRunCount(plan.Entries, measured, plan.Runs); err != nil {
		fail("%v", err)
	}
	for _, entry := range plan.Entries {
		if entry.GapOver == "" {
			continue
		}
		line, failed := replayGateGapCheck(replayGateGapToleranceBytes, entry, byEntry[entry.GapOver], byEntry[entry.Name])
		if failed {
			fail("%s: the floor promises less than was measured", line)
			continue
		}
		plan.Logf("%s", line)
	}
	return failures
}

func TestFinalizerFirstRequestKeepsAFloorOfItsAllocationFree(t *testing.T) {
	statesDir := os.Getenv(replayGateStatesEnv)
	if statesDir == "" {
		t.Skipf("%s is not set: it names the directory of the recorded and scripted states the gate replays, which live outside the repository with the captures they pin", replayGateStatesEnv)
	}
	if os.Getenv(replayWorkBaseEnv) == "" {
		t.Fatalf("%s is not set: a replay needs a short directory to create its run directory in", replayWorkBaseEnv)
	}
	selected, err := replayGateSelection(replayGateEntries, os.Getenv(replayGateShardEnv))
	if err != nil {
		t.Fatal(err)
	}
	failures := replayGate(replayGatePlan{
		Entries: selected, StatesDir: statesDir,
		ReportDir: os.Getenv(replayGateReportDirEnv), TempDir: t.TempDir,
		RunDir: os.Getenv(replayRunDirEnv), Runs: replayGateRunsPerState, Floor: replayGateFloor,
		Replay: func(entry replayGateEntry, n int, runDir, outDir string) (replayGateRun, error) {
			return replayGateRunInOwnProcess(os.Args[0], entry, n, runDir, outDir)
		},
		Logf: t.Logf,
	})
	for _, failure := range failures {
		t.Error(failure)
	}
}
