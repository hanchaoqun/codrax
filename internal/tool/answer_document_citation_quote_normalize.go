package tool

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/hanchaoqun/codrax/internal/logging"
	"github.com/hanchaoqun/codrax/internal/tool/width"
	"github.com/hanchaoqun/codrax/internal/types"
)

func normalizeCurrentSourceCitationQuotes(doc *types.AnswerDocumentV2, ctx *types.BusContext) int {
	if doc == nil || ctx == nil || len(doc.Citations) == 0 {
		return 0
	}
	// Observation-only runs (the user explicitly excluded current-source
	// analysis — typed ExcludesCurrentSource carrier) have no
	// current-source citations to repair by definition: the pass is
	// inert instead of reading files the user asked the run not to
	// touch (customer OOM 2026-07-03 was such a run).
	if ctx.AnalysisIR != nil && ctx.AnalysisIR.RequestModel.ExternalObservationPolicy.ExcludesCurrentSource() {
		return 0
	}
	repoRoot := strings.TrimSpace(ctx.RepoRoot)
	if repoRoot == "" && ctx.Mutable != nil {
		repoRoot = strings.TrimSpace(ctx.Mutable.RepoRoot())
	}
	if repoRoot == "" {
		return 0
	}
	artifactPaths := runtimeArtifactCitationPathSet(ctx)
	// Per-document line cache: the same file cited N times is read once.
	// Quote normalization is optional enrichment, so an unreadable or
	// oversized file simply keeps the model's own quote — a nil cache
	// entry remembers the miss and never re-reads.
	lineCache := map[string][]string{}
	fixed := 0
	for i := range doc.Citations {
		cit := &doc.Citations[i]
		if cit.Line <= 0 || cit.LineEnd > cit.Line || strings.TrimSpace(cit.NegativePattern) != "" {
			continue
		}
		// A citation naming the attached/referenced runtime artifact is
		// runtime provenance, not current source — never read it as a
		// source file (typed artifact spelling match, defense in depth
		// on top of the size bound).
		// A citation by a stated trace file name is read as that capture
		// (Citation.ValidationFile), as one by its path is.
		if citationFileIsRuntimeArtifact(artifactPaths, cit.ValidationFile()) {
			continue
		}
		line, ok := currentSourceCitationLine(repoRoot, cit.ValidationFile(), cit.Line, lineCache)
		if !ok {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.TrimSpace(cit.Quote) == line {
			continue
		}
		cit.Quote = line
		fixed++
	}
	return fixed
}

// normalizeInvalidCurrentSourceCitationRows removes current-source citations
// whose authorized path is provably absent or whose declared line interval is
// provably outside the cited file, plus
// citations whose entire declared interval is physically present but blank. A
// blank interval cannot support a non-empty model-authored quote (the r599
// witness cited a blank __init__.py:2 as "import _fastlex"), nor can it provide
// any source fact when the quote is empty. This is a physical
// file/range/content check over the typed citation pool; it never scans the
// user request, answer prose, or model reasoning.
//
// The check is deliberately narrow:
//   - runtime-artifact and negative-search citations belong to separate
//     authorities and are left untouched;
//   - permission failures, sensitive, oversized, or out-of-repository files remain
//     for their existing validators instead of being guessed invalid;
//   - only a successfully read source file can prove an out-of-bounds line;
//   - a failed read proves nothing by itself: absent paths need a separate
//     authorized, symlink-free filesystem check; external claim refs stay put.
//
// Removing the pool entry (rather than merely clearing its quote) prevents
// a model-authored quote from another file being carried by an impossible
// target such as small.go:4346. The shared drop helper remaps every
// surviving citation_ref and detaches refs to the rejected entry.
func normalizeInvalidCurrentSourceCitationRows(doc *types.AnswerDocumentV2, ctx *types.BusContext) int {
	if doc == nil || ctx == nil || len(doc.Citations) == 0 {
		return 0
	}
	if ctx.AnalysisIR != nil && ctx.AnalysisIR.RequestModel.ExternalObservationPolicy.ExcludesCurrentSource() {
		return 0
	}
	repoRoot := strings.TrimSpace(ctx.RepoRoot)
	if repoRoot == "" && ctx.Mutable != nil {
		repoRoot = strings.TrimSpace(ctx.Mutable.RepoRoot())
	}
	if repoRoot == "" {
		return 0
	}

	artifactPaths := runtimeArtifactCitationPathSet(ctx)
	lineCache := map[string][]string{}
	externalRefs := currentSourceCitationExternalClaimRefs(doc)
	remove := make(map[int]bool)
	for i, cit := range doc.Citations {
		if cit.Line <= 0 || strings.TrimSpace(cit.NegativePattern) != "" {
			continue
		}
		if citationFileIsRuntimeArtifact(artifactPaths, cit.ValidationFile()) {
			continue
		}
		lines, ok := currentSourceCitationLines(repoRoot, cit.ValidationFile(), lineCache)
		if !ok {
			if !externalRefs[i] && currentSourceCitationProvenAbsent(ctx, repoRoot, cit) {
				remove[i] = true
			}
			continue
		}
		lineCount := len(lines)
		// strings.Split("line\n", "\n") carries a terminal sentinel after
		// the final newline; it is not an addressable extra source line.
		if lineCount > 0 && lines[lineCount-1] == "" {
			lineCount--
		}
		lastLine := cit.Line
		if cit.LineEnd > lastLine {
			lastLine = cit.LineEnd
		}
		if cit.Line > lineCount || lastLine > lineCount {
			remove[i] = true
			continue
		}
		// Multi-line ranges may legitimately start/end on blank formatting
		// rows, but a range made entirely of whitespace is no more evidentiary
		// than one blank row. Keep a range as soon as one addressed row is
		// non-blank; quote verification remains the independent quote pass.
		nonBlank := false
		for lineIndex := cit.Line - 1; lineIndex < lastLine; lineIndex++ {
			if strings.TrimSpace(lines[lineIndex]) != "" {
				nonBlank = true
				break
			}
		}
		if !nonBlank {
			remove[i] = true
		}
	}
	if len(remove) == 0 {
		return 0
	}
	return dropAnswerDocumentCitationsByIndex(doc, remove, "current_source_citation_row_invalid")
}

func currentSourceCitationLine(repoRoot, file string, lineNo int, lineCache map[string][]string) (string, bool) {
	if lineNo <= 0 {
		return "", false
	}
	lines, ok := currentSourceCitationLines(repoRoot, file, lineCache)
	if !ok || lineNo > len(lines) {
		return "", false
	}
	return lines[lineNo-1], true
}

func currentSourceCitationLines(repoRoot, file string, lineCache map[string][]string) ([]string, bool) {
	path, ok := currentSourceCitationPath(repoRoot, file)
	if !ok {
		return nil, false
	}
	if lineCache != nil {
		if cached, seen := lineCache[path]; seen {
			return cached, cached != nil
		}
	}
	// SEC #26 必修② (2026-07-10): the citation quote backfill is an
	// internal read point that bypasses the tool-layer gates — a forged
	// citation naming the live credential store (providers.yaml:4) would
	// otherwise MATERIALIZE the real api_key line into the grounded
	// answer. Consult the same shared authority as read_file/grep; on
	// deny the model's own quote is kept un-backfilled (never real
	// content), matching the existing unreadable-file semantics.
	if types.IsSensitiveConfigFilePath(path) {
		logging.Warning("[emit_answer_document] citation quote normalize refused a configuration credentials file citation (quote left un-backfilled)")
		if lineCache != nil {
			lineCache[path] = nil
		}
		return nil, false
	}
	// Bounded read (customer OOM 2026-07-03): a citation file field can
	// name a multi-GiB runtime artifact inside the repo directory —
	// stat first and skip this optional quote repair instead of slurping
	// the file (the incident slurped a 1104 MiB trace at finalize and
	// lost the whole run to a Windows commit-limit OOM).
	data, err := width.ReadFileBounded(path, 0)
	if err != nil {
		var oversized *width.ErrSourceReadOversized
		if errors.As(err, &oversized) {
			logging.Warning("[emit_answer_document] citation quote normalize skipped %s: %v", file, err)
		}
		if lineCache != nil {
			lineCache[path] = nil
		}
		return nil, false
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if lineCache != nil {
		lineCache[path] = lines
	}
	return lines, true
}

func currentSourceCitationPath(repoRoot, file string) (string, bool) {
	repoRoot = strings.TrimSpace(repoRoot)
	file = strings.TrimSpace(file)
	if repoRoot == "" || file == "" {
		return "", false
	}
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", false
	}
	var path string
	if filepath.IsAbs(file) {
		path = filepath.Clean(file)
	} else {
		path = filepath.Join(root, filepath.FromSlash(file))
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." || filepath.IsAbs(rel) {
		return "", false
	}
	return path, true
}

// answerDocumentHasQuotelessCurrentSourceCitation reports whether any
// citation normalizeCurrentSourceCitationQuotes could plausibly enrich
// (single-line, non-negative-pattern, not a runtime artifact) is still
// missing a quote. Gate for the post-repair quote passes (end of the
// pre-emit chain + pre-persist): repair passes mint citations as bare
// file:line, and the first pass runs before those citations exist.
//
// Honest bound (QCE review 2026-07-05 finding 9): the gate cannot tell a
// freshly minted bare citation from a model-emitted bare citation the first
// pass already failed to fill (missing file, oversized, out-of-repo path) —
// for the latter it re-opens on every later pass at the bounded cost of one
// stat/read attempt per cited file per pass. Runtime-artifact citations are
// excluded here so a GiB-scale trace attachment never keeps the gate open.
func answerDocumentHasQuotelessCurrentSourceCitation(doc *types.AnswerDocumentV2, ctx *types.BusContext) bool {
	if doc == nil {
		return false
	}
	artifactPaths := runtimeArtifactCitationPathSet(ctx)
	for _, cit := range doc.Citations {
		if cit.Line <= 0 || cit.LineEnd > cit.Line || strings.TrimSpace(cit.NegativePattern) != "" {
			continue
		}
		if citationFileIsRuntimeArtifact(artifactPaths, cit.ValidationFile()) {
			continue
		}
		if strings.TrimSpace(cit.Quote) == "" {
			return true
		}
	}
	return false
}

func logCurrentSourceCitationQuoteRepairs(toolName string, fixed int) {
	if fixed <= 0 {
		return
	}
	logging.Warning("[%s] repaired %d citation quote(s) from current source file:line", toolName, fixed)
}

// recordCitationQuoteRewriteDegradation books deterministic
// current-source citation-quote rewrites on the typed degradation
// ledger (EVALFIX-2E CLASS 5) so the last-mile disclosure footer can
// surface the aggregate count. Called beside the WARN at every
// HEALTHY-lane normalizeCurrentSourceCitationQuotes call site
// (emit-time first pass, pre-emit chain tail, pre-persist pass).
// The degraded-export lane deliberately does NOT call this — that lane
// self-discloses via the citation_quote_backfill entry of the degraded
// footer (degradedSectionDisplayNames), and booking it here would
// double-disclose.
func recordCitationQuoteRewriteDegradation(ctx *types.BusContext, fixed int) {
	if ctx == nil || ctx.Mutable == nil || fixed <= 0 {
		return
	}
	ctx.Mutable.AppendDegradation(types.DegradeLaneCitationQuoteRewrite, fixed)
}

// runtimeArtifactCitationPathSet collects the typed attachment spellings of
// the run's runtime artifacts (trace / log), normalized to slash-form plus
// basename, so citation files naming them are recognized verbatim — never
// by content sniffing or prose matching.
//
// Spellings are stored case-folded (CSP #63 / CPD 核验 P3): the path-shape
// lane (types.RuntimeArtifactPathKind) already lowercases before matching,
// so a model-drifted case variant like `Attached_Trace.txt` was recognized
// by the shape lane but slipped past this typed set on the three faces that
// consult only the set (citation quote normalize ×2 + current-source
// metadata surface terms). Folding both sides realigns the two lanes; real
// source paths are unaffected because they are never in this set.
func runtimeArtifactCitationPathSet(ctx *types.BusContext) map[string]bool {
	if ctx == nil {
		return nil
	}
	out := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" || raw == "-" {
			return
		}
		clean := strings.ToLower(filepath.ToSlash(filepath.Clean(raw)))
		out[clean] = true
		if base := filepath.Base(clean); base != "" && base != "." {
			out[base] = true
		}
	}
	// AttachedHitraceSource is the trace attachment's user spelling —
	// the GiB-scale artifact class this guard exists for. AttachedLog
	// carries pasted excerpt CONTENT, not a path, so it has no spelling
	// to match; log-path citations are already covered by the size
	// bound.
	add(ctx.AttachedHitraceSource)
	// CPD #58 (2026-07-05): the blob MATERIALIZATION spellings are typed
	// too — Codrax itself writes the attachment body to
	// `<WorkDir>/attached_trace.txt` (and companions), and models cite
	// that path verbatim (donghu specimen: 4 citations naming
	// `.codrax/blob/<session>/attached_trace.txt:<line>` rendered as a
	// source bibliography). The basenames are SYSTEM-RESERVED
	// (types.ReservedRuntimeArtifactBlobBasenames, single authority with
	// the blob writer), so a basename match is a reservation match, not
	// content sniffing. This aligns the typed spelling lane with the
	// path-shape lane, which already recognized these names.
	for _, reserved := range types.ReservedRuntimeArtifactBlobBasenames() {
		add(reserved)
	}
	return out
}

// citationFileIsRuntimeArtifact reports whether a citation file field names
// one of the run's runtime artifacts (case-folded cleaned-path or basename
// match — the set side folds too; see runtimeArtifactCitationPathSet).
//
// CSP63-FIX 件B (§29.121): engine blob-session spellings are a third typed
// lane. trace_query offload files (`trace-query-result-*.json` /
// `trace_query-*.txt`) live under the codrax blob root but are neither
// artifact-shaped (path-kind lane) nor reserved attachment basenames
// (spelling-set lane), so a blob offload citation slipped through every
// artifact recognition consumer and rendered into the source bibliography
// (adversarial witness run -052241, md:966). Recognizing the typed blob-root
// structural lane HERE — the single shared recognition authority — keeps the
// pool-cleanup, disclosure, quote-skip, quoteless-gate, artifact-quote-check,
// and metadata-surface consumers aligned on the same record family (the CPD
// #58 lane-alignment principle). Repository source paths never live under
// the blob root, so their treatment is byte-identical.
func citationFileIsRuntimeArtifact(artifactPaths map[string]bool, file string) bool {
	file = strings.TrimSpace(file)
	if file == "" {
		return false
	}
	if types.IsCodraxBlobSessionPath(file) {
		return true
	}
	if len(artifactPaths) == 0 {
		return false
	}
	clean := strings.ToLower(filepath.ToSlash(filepath.Clean(file)))
	return artifactPaths[clean] || artifactPaths[filepath.Base(clean)]
}
