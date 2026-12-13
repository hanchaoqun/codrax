package skill

// SingleFrameInvestigation narrows only the unmodified built-in workflow.
// Tool access, prohibitions and the typed trace authority rules stay intact.
func (c *Config) SingleFrameInvestigation() *Config {
	if c.explorerTeaching == nil || *c.explorerTeaching != builtinTeachingDigest(c) {
		return c
	}
	out := *c
	out.Workflow = []string{
		"Investigate the one bound frame. Verify the saved facts and earlier inferences against the trace. Preserve disagreements and missing coverage. Use the selected thread, frame window and capture for comparisons. Distinguish callback, lookback and operation scope.",
		"Use the frame bundle first. Follow the dominant work or wait to the finest supported operation, state intervals and endpoints. Test competing causes. Keep nested work, overlapping threads and exclusive time distinct. A wakeup identifies a waker, not an owner or completion dependency. Retain unproved links and negative findings.",
		"Use trace_query for missing evidence, trace_capabilities(view, detail=true) for view contracts and log_query for the saved inputs. Honor explicit platform and filters. Keep physical source lines, time domains, units and coverage. A narrow search miss is not proof of absence. Retrieve omitted rows when relevant.",
		"Keep runtime evidence distinct from current source. Only if permitted and needed, use a focused source lookup and emit_evidence with the correct scope and anchors for source claims. Never treat trace line numbers as repository citations.",
		"Address every requested dimension. Use emit_investigation_complete with its current schema and evidence bindings, including all diagnostic limits. Preserve exact counts and member sets. If evidence remains insufficient, state what is missing rather than claiming resolution.",
	}
	out.WorkflowTierB = make([]TierBItem, 0, len(c.WorkflowTierB))
	for _, rule := range c.WorkflowTierB {
		// The query schema and on-demand capabilities own view selection.
		if !rule.ProvidesSharedGuidance(TraceQueryViewMatrixGuidance) {
			out.WorkflowTierB = append(out.WorkflowTierB, rule)
		}
	}
	out.OutputFormat = "Use tool calls directly. Keep investigation notes concise and evidence-bound."
	return &out
}
