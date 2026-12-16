package outputdump

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hanchaoqun/codrax/internal/attachment"
	"github.com/hanchaoqun/codrax/internal/filegeneration"
	"github.com/hanchaoqun/codrax/internal/hitraceconv"
	"github.com/hanchaoqun/codrax/internal/logging"
	"github.com/hanchaoqun/codrax/internal/mermaidcompat"
	"github.com/hanchaoqun/codrax/internal/preview"
	"github.com/hanchaoqun/codrax/internal/types"

	"github.com/hanchaoqun/codrax/internal/tracefence"
)

// Ext is the suffix used for both the prune glob and new files.
// Hard-coded so the prune sweep never touches unrelated content the
// operator may have placed in the directory.
const Ext = ".md"

// HTMLExt is the sibling browser-ready artifact written next to every
// markdown dump. The markdown file remains the authoritative raw output; the
// HTML is a deterministic system rendering of the same bytes.
const HTMLExt = ".html"

// RootCauseJSONExt is the separate structured trace diagnosis written beside
// the full Markdown/HTML answer. Trace runs also write an unavailable empty
// artifact when no valid model-owned selection reached persistence.
const RootCauseJSONExt = ".root-causes.json"

// Args bundles the inputs Write needs. Every caller supplies the raw
// user request text and the raw markdown answer body that reached the
// user's visible answer surface. Terminal chrome, ANSI styling, and
// preview hints are intentionally excluded.
type Args struct {
	Dir              string
	Max              int
	Language         string
	Request          string
	Answer           string
	AnswerSurfaces   *types.AnswerRenderedSurfaces
	HasLog           bool
	LogBytes         int
	HasTrace         bool
	TraceBytes       int
	RuntimeArtifacts []RuntimeArtifact
	RootCauseReport  *types.TraceRootCauseReportV2
	// RequireRootCauseJSON is typed Trace-analysis scope, independent of
	// HasTrace (which describes the visible attachment footnote).
	RequireRootCauseJSON bool
	// RootCauseUnavailableReason is a typed construction reason for the
	// default sidecar and --root-causes-out envelope when RootCauseReport is nil. It is
	// never rendered into the user answer or used to derive a conclusion.
	RootCauseUnavailableReason string
	Now                        time.Time
	PID                        int
}

type RuntimeArtifact struct {
	Kind   string
	Source string
	Bytes  int
	Detail string
	// Presentation metadata stays process-local and grants no input authority.
	previewOnly      bool
	fileBytesKnown   bool
	preparedMaterial *attachment.TraceMaterialDisplay
	inputChannel     string
	filePath         string
	fileGeneration   filegeneration.Identity
	// Carrier is typed construction provenance for hard-gate consumers. It is
	// intentionally not rendered: Source/Detail remain the report surface,
	// while request-path admission must never reverse-engineer origin from
	// those prose fields.
	Carrier RuntimeArtifactCarrier

	// traceBundleArtifact retains the typed child until BuildBody formats
	// its capability. HTML is rendered from those exact Markdown bytes, so
	// both report faces consume one fact source.
	traceBundleArtifact *hitraceconv.Artifact

	// The bundle parent retains the original, pre-dedup child list. Report
	// quality disclosure must see duplicate child paths and apply one global
	// budget; reconstructing it from visible table rows would lose both facts.
	traceBundleScope     string
	traceBundleArtifacts []hitraceconv.Artifact
}

type RuntimeArtifactCarrier string

const (
	RuntimeArtifactCarrierDirectRequestPath RuntimeArtifactCarrier = "direct_request_path"
	RuntimeArtifactCarrierBundleChild       RuntimeArtifactCarrier = "bundle_child"
	RuntimeArtifactCarrierAttachment        RuntimeArtifactCarrier = "attachment"
)

const runtimeArtifactMetadataScanBytes = 1 << 20

var requestPathTokenRE = regexp.MustCompile(`[^\s"'` + "`" + `<>()[\]{}，。；;、]+`)

// Result reports the artifacts written for one answer dump. A
// markdown path can be present while HTML is empty when the secondary render
// failed; answer delivery must not depend on either presentation artifact.
type Result struct {
	MarkdownPath      string
	HTMLPath          string
	RootCauseJSONPath string
	// Unlike presentation dump failures, a mandatory sidecar write failure
	// must be returned to the programmatic caller without discarding the answer.
	RootCauseJSONError error
}

// Write persists the rendered final answer + the user question to
// <dir>/<timestamp>-<pid>.md and prunes oldest files past the retention
// cap. It returns the written path on success. Legacy best-effort: every IO
// error is logged at WARN and swallowed, because transcript dumping is
// a UX affordance. Machine-readable callers use WriteResult to inspect
// RootCauseJSONError separately from the model answer.
func Write(a Args) string {
	return WriteResult(a).MarkdownPath
}

// WriteResult persists the markdown dump and a sibling self-contained HTML
// rendering plus a mandatory Trace root-cause sidecar. Retention counts runs:
// markdown bundles and standalone JSON failures. JSON file IO errors are
// returned separately; they must not cause callers to suppress the answer.
//
// When explicit report targets are registered (SetExplicitReport, CLI
// --report-md / --report-html), the SAME composed body is additionally
// written to those exact paths. The default-dir dump above is unchanged by
// their presence — unless ExplicitReport.SuppressDefaultDir is set
// (output_dump_enabled=false + explicit CLI request), in which case only
// the explicit paths write and the returned Result stays empty so callers
// treat the default dump as disabled.
func WriteResult(a Args) Result {
	explicit := explicitReportSnapshot()
	writeDefault := a.Dir != "" && !explicit.SuppressDefaultDir
	if !writeDefault && !explicit.hasTarget() {
		return Result{}
	}
	body := BuildBody(a)
	prepare := sync.OnceValues(func() (func(string) string, error) {
		return preview.PrepareStandaloneMarkdownHTML([]byte(body))
	})
	render := func(title string) (string, error) {
		page, err := prepare()
		if err != nil {
			return "", err
		}
		return page(title), nil
	}
	var result Result
	if writeDefault {
		result = writeDefaultDump(a, body, render)
	}
	if explicitRootCausePath := writeExplicitReportCopies(explicit, body, render, a.RootCauseReport, a.RootCauseUnavailableReason, a.comparisonReport()); explicitRootCausePath != "" {
		result.RootCauseJSONPath = explicitRootCausePath
	}
	return result
}

// writeDefaultDump is the historical default-directory dump: mkdir, prune
// retention, write the canonical <timestamp>-<pid>.md, then its .html
// sibling. body is the already-composed BuildBody product shared with any
// explicit report copies.
func writeDefaultDump(a Args, body string, render func(string) (string, error)) Result {
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		logging.Warning("[output_dump] mkdir %s failed: %v", a.Dir, err)
		if requiresDefaultRootCauseSidecar(a) {
			return Result{RootCauseJSONError: fmt.Errorf("create trace root-cause output directory: %w", err)}
		}
		return Result{}
	}
	PruneDir(a.Dir, a.Max)
	name := FileName(a.Now, a.PID)
	path := filepath.Join(a.Dir, name)
	result := writeDefaultRootCauseSidecar(a, path)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		logging.Warning("[output_dump] write %s failed: %v", path, err)
		return result
	}
	logging.Info("[output_dump] wrote %s (%d bytes)", path, len(body))
	result.MarkdownPath = path
	writeAnswerSurfaces(a, path, body)
	htmlPath := HTMLPathForMarkdown(path)
	if htmlPath == "" {
		return result
	}
	htmlBody, err := render(filepath.Base(path))
	if err != nil {
		logging.Warning("[output_dump] render html for %s failed: %v", path, err)
		return result
	}
	if err := os.WriteFile(htmlPath, []byte(htmlBody), 0o644); err != nil {
		logging.Warning("[output_dump] write %s failed: %v", htmlPath, err)
		return result
	}
	logging.Info("[output_dump] wrote %s (%d bytes)", htmlPath, len(htmlBody))
	result.HTMLPath = htmlPath
	return result
}

// FileName returns the canonical filename, matching tool.SessionDirName's
// `YYYYMMDD-HHMMSS.mmm-<pid>` shape so dump files line up 1:1 with
// .codrax/blob/<id>/ session dirs when the blob layout is enabled.
func FileName(now time.Time, pid int) string {
	if now.IsZero() {
		now = time.Now()
	}
	if pid == 0 {
		pid = os.Getpid()
	}
	return fmt.Sprintf("%s-%d%s",
		now.Format("20060102-150405.000"),
		pid,
		Ext,
	)
}

// BuildBody composes the markdown dump body. No frontmatter: by user
// contract the file carries H1 request/answer sections. Attachments
// surface as a compact typed table when source metadata is available,
// otherwise as legacy quoted footnote lines under the request.
//
// UX-ANCHOR 件d (§29.61.7 user ruling, 2026-07-14): the 问题 section is the
// customer's own input echoed back — it renders as a VERBATIM text fence,
// never as markdown. A request written with #/*/_/```/<tag> markup used to
// re-render as headings/emphasis/raw-HTML in the dump; now the md face
// carries the raw bytes inside a content-aware backtick fence and the HTML
// face falls out as one escaped <pre> (the injection surface closes with it).
func BuildBody(a Args) string {
	var b strings.Builder
	labels := dumpLabels(a.Language)
	perfCaptureGroups := runtimePerfCaptureGroups(a.RuntimeArtifacts)
	perfCaptureDisclosures := hitraceconv.PerfCaptureDisclosuresForGroups(perfCaptureGroups)
	b.WriteString("# ")
	b.WriteString(labels.Question)
	b.WriteString("\n\n")
	if req := a.Request; strings.TrimRight(req, "\n") == "" {
		b.WriteString(labels.Empty)
		b.WriteString("\n")
	} else {
		// A frame dispatch can carry an internal evidence packet after the
		// task description. Only the frame and scenario identify the public task.
		description, packet, framed := strings.Cut(req, "\n只打开以下 Trace 裁片，每侧最多一份。\n")
		if framed && strings.Contains(packet, "目标 Trace 裁片：") {
			for _, line := range strings.Split(packet, "\n") {
				frame, _, hasThread := strings.Cut(line, "：线程号 ")
				if hasThread && strings.HasPrefix(frame, "目标帧 ") {
					req = frame + " 耗时分析"
					for _, line := range strings.Split(description, "\n") {
						if strings.HasPrefix(line, "本次操作记录（场景信息）：") {
							req += "\n" + line
						}
					}
					break
				}
			}
		}
		b.WriteString(questionVerbatimFence(req))
		b.WriteString("\n")
	}
	if len(a.RuntimeArtifacts) > 0 {
		b.WriteString("\n## ")
		b.WriteString(labels.RuntimeArtifacts)
		b.WriteString("\n\n")
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", labels.Kind, labels.Source, labels.Size, labels.Detail)
		b.WriteString("|---|---|---:|---|\n")
		for _, artifact := range a.RuntimeArtifacts {
			detail := artifact.DisplayDetail(a.Language)
			if typed := artifact.traceBundleArtifact; typed != nil {
				disclosure := hitraceconv.PerfCaptureDisclosureForArtifact(*typed)
				if disclosure.Present {
					detail = appendDetail("perftrace text artifact", detail)
					detail = appendDetail(detail, "manifest_disclosure_only=true")
					detail = appendDetail(detail, "validation=trace_query_v2_three_faces_required")
				} else {
					for _, field := range hitraceconv.FormatPerfArtifactDetailFields(a.Language, *typed) {
						detail = appendDetail(detail, field)
					}
				}
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n",
				escapeMarkdownTableCell(artifact.DisplayKind()),
				escapeMarkdownTableCell(firstNonEmpty(artifact.Source, "(unknown)")),
				escapeMarkdownTableCell(artifact.DisplaySize(a.Language)),
				escapeMarkdownTableCell(detail))
		}
		if len(perfCaptureDisclosures) > 0 {
			b.WriteString("\n### ")
			b.WriteString(labels.InputQuality)
			for _, disclosure := range perfCaptureDisclosures {
				compact := hitraceconv.FormatPerfCaptureCompact(a.Language, disclosure)
				if compact == "" {
					continue
				}
				b.WriteString("\n\n- ")
				b.WriteString(compact)
				if next := hitraceconv.FormatPerfCaptureNextBoundary(a.Language, disclosure); next != "" {
					b.WriteString("\n  - ")
					b.WriteString(next)
				}
			}
			b.WriteString("\n")
		}
	} else if a.HasLog {
		fmt.Fprintf(&b, "\n> %s: log (%s)\n", labels.Attachment, HumanBytes(a.LogBytes))
	}
	if len(a.RuntimeArtifacts) == 0 && a.HasTrace {
		fmt.Fprintf(&b, "\n> %s: htrace (%s)\n", labels.Attachment, HumanBytes(a.TraceBytes))
	}
	b.WriteString("\n# ")
	b.WriteString(labels.Answer)
	b.WriteString("\n\n")
	ans := strings.TrimRight(a.Answer, "\n")
	if ans == "" {
		ans = labels.Empty
	}
	ans = mermaidcompat.NormalizeMarkdownMermaidFences(ans)
	b.WriteString(ans)
	b.WriteString("\n")
	return b.String()
}

// questionFenceInfoToken is the typed second info token on the 问题 verbatim
// fence ("```text codrax-user-request"). It exists so the HTML renderer can
// never re-interpret customer input: with a non-bare info string the preview
// face skips BOTH content-sniffing lanes (mermaid body sniffing requires a
// bare "text" info; the trace-projection classifier treats any explicit
// non-projection token as a typed non-projection claim) and the fence falls
// through to the plain escaped <pre> arm.
const questionFenceInfoToken = tracefence.UserRequestInfoToken

// questionVerbatimFence wraps the raw request bytes in a backtick text fence.
// Fence-collision protection is content-aware: the fence is one backtick
// LONGER than the longest backtick run anywhere in the request (minimum 3),
// so no request line can close the fence early. The body is byte-verbatim;
// only a terminating newline is appended when the request lacks one (the
// closing fence needs its own line).
func questionVerbatimFence(request string) string {
	fence := strings.Repeat("`", questionFenceLength(request))
	var b strings.Builder
	b.WriteString(fence)
	b.WriteString("text ")
	b.WriteString(questionFenceInfoToken)
	b.WriteString("\n")
	b.WriteString(request)
	if !strings.HasSuffix(request, "\n") {
		b.WriteString("\n")
	}
	b.WriteString(fence)
	return b.String()
}

func questionFenceLength(request string) int {
	longest, run := 0, 0
	for i := 0; i < len(request); i++ {
		if request[i] == '`' {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	if longest+1 > 3 {
		return longest + 1
	}
	return 3
}

type dumpTextLabels struct {
	Question         string
	Answer           string
	RuntimeArtifacts string
	InputQuality     string
	Kind             string
	Source           string
	Size             string
	Detail           string
	Attachment       string
	Empty            string
}

func dumpLabels(lang string) dumpTextLabels {
	if strings.EqualFold(strings.TrimSpace(lang), "en") {
		return dumpTextLabels{
			Question:         "Question",
			Answer:           "Answer",
			RuntimeArtifacts: "Runtime Artifacts",
			InputQuality:     "Input quality (raw perf)",
			Kind:             "kind",
			Source:           "source",
			Size:             "size",
			Detail:           "detail",
			Attachment:       "attachment",
			Empty:            "(empty)",
		}
	}
	return dumpTextLabels{
		Question:         "问题",
		Answer:           "回答",
		RuntimeArtifacts: "运行时附件",
		InputQuality:     "输入质量（raw perf）",
		Kind:             "类型",
		Source:           "来源",
		Size:             "大小",
		Detail:           "详情",
		Attachment:       "附件",
		Empty:            "(空)",
	}
}

func RuntimeArtifactsFromAttachment(kind, body string, materials ...*attachment.TraceMaterial) []RuntimeArtifact {
	kind = strings.TrimSpace(kind)
	if kind == "" || body == "" {
		return nil
	}
	segments := attachmentSegments(body)
	out := make([]RuntimeArtifact, 0, len(segments))
	for _, segment := range segments {
		artifacts := runtimeArtifactsForSegment(kind, segment.source, segment.body)
		for index := range artifacts {
			artifacts[index].Carrier = RuntimeArtifactCarrierAttachment
			artifacts[index].inputChannel = kind
			artifacts[index].previewOnly = index == 0
			if index > 0 {
				artifacts[index].Carrier = RuntimeArtifactCarrierBundleChild
			}
		}
		out = append(out, artifacts...)
	}
	// A source header is only a label. Only a current in-process preparation
	// receipt can bind this exact preview to original/query file generations.
	if kind == "trace" && len(materials) == 1 && materials[0] != nil && len(segments) == 1 && len(out) > 0 {
		if metadata, err := materials[0].DisplayMetadata(context.Background(), body); err == nil {
			out[0].preparedMaterial = &metadata
			out[0].Source = metadata.SourcePath
			out[0].previewOnly = false
			out[0].fileBytesKnown = true
			out[0].Bytes = safeInt64ToInt(metadata.SourceBytes)
			out[0].filePath = metadata.SourcePath
			out[0].fileGeneration, _ = metadata.FileGeneration(metadata.SourcePath)
			for index := 1; index < len(out); index++ {
				member := traceBundleArtifactFilePath(metadata.QueryPath, out[index].Source)
				if id, ok := metadata.FileGeneration(member); ok {
					out[index].Bytes = safeInt64ToInt(id.Size())
					out[index].fileBytesKnown = true
				}
			}
		}
	}
	return out
}

// RuntimeArtifactsFromRequest reports explicit runtime artifact paths written in
// the user request. This is a transparency surface for terminal/dump UX only:
// it does not classify intent or decide whether current source evidence is
// required. Path-shaped tokens are accepted by canonical suffix/type helpers or
// by content sniffing when the path has an explicit locator and is readable.
func RuntimeArtifactsFromRequest(request string) []RuntimeArtifact {
	request = strings.TrimSpace(request)
	if request == "" {
		return nil
	}
	seen := map[string]bool{}
	var out []RuntimeArtifact
	add := func(raw string) {
		source := normalizeRequestRuntimeArtifactPath(raw)
		if source == "" {
			return
		}
		// A path written by name in the question may be glued directly to
		// surrounding CJK prose with no whitespace (e.g.
		// "分析/tmp/frame.systrace的卡顿"). Carve the embedded artifact path
		// out so the runtime-artifact attachment still surfaces in the dump.
		// Only override when the carve yields a recognized artifact path;
		// otherwise keep the raw token so the explicit-locator content-sniff
		// fallback below still runs for non-suffixed runtime files.
		if carved := types.RuntimeArtifactPathInToken(source); carved != "" {
			source = carved
		}
		if seen[source] {
			return
		}
		kind, resolved := runtimeArtifactKindForRequestPath(source)
		if kind == "" {
			return
		}
		seen[source] = true
		out = append(out, runtimeArtifactsForRequestPath(kind, source, resolved)...)
	}
	for _, token := range requestPathTokenRE.FindAllString(request, -1) {
		add(token)
	}
	// Preserve a user-named path containing spaces when it is carried as one
	// quoted argument in prose. This is artifact identity discovery only; it
	// never classifies the request's intent.
	for _, quote := range []byte{'"', '\'', '`'} {
		for start := 0; start < len(request); {
			left := strings.IndexByte(request[start:], quote)
			if left < 0 {
				break
			}
			left += start
			right := strings.IndexByte(request[left+1:], quote)
			if right < 0 {
				break
			}
			right += left + 1
			add(request[left+1 : right])
			start = right + 1
		}
	}
	return out
}

func MergeRuntimeArtifacts(groups ...[]RuntimeArtifact) []RuntimeArtifact {
	var out []RuntimeArtifact
	for _, group := range groups {
		for _, artifact := range group {
			if strings.TrimSpace(artifact.Kind) == "" && strings.TrimSpace(artifact.Source) == "" {
				continue
			}
			merged := false
			for index := range out {
				if samePreparedOriginalDisplayRoot(out[index], artifact) {
					if artifact.preparedMaterial != nil {
						out[index] = artifact
					}
					merged = true
					break
				}
				if sameRuntimeArtifactDisplayKey(out[index], artifact) {
					merged = true
					break
				}
			}
			if !merged {
				out = append(out, artifact)
			}
		}
	}
	return out
}

func runtimePerfCaptureGroups(artifacts []RuntimeArtifact) []hitraceconv.PerfCaptureArtifactGroup {
	var groups []hitraceconv.PerfCaptureArtifactGroup
	for _, artifact := range artifacts {
		if len(artifact.traceBundleArtifacts) == 0 {
			continue
		}
		groups = append(groups, hitraceconv.PerfCaptureArtifactGroup{
			Scope: artifact.traceBundleScope,
			Artifacts: append([]hitraceconv.Artifact(nil),
				artifact.traceBundleArtifacts...),
		})
	}
	return groups
}

func normalizeRequestRuntimeArtifactPath(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, "`\"'<> \t\r\n，。；;、()[]{}")
	s = strings.TrimSuffix(s, ":")
	s = strings.ReplaceAll(s, "\\", "/")
	return strings.TrimSpace(s)
}

func runtimeArtifactKindForRequestPath(path string) (string, string) {
	path = normalizeRequestRuntimeArtifactPath(path)
	if path == "" {
		return "", ""
	}
	if kind := types.RuntimeArtifactPathKind(path); kind != "" {
		return kind, resolveRequestRuntimeArtifactPath(path)
	}
	if !requestPathHasExplicitLocator(path) {
		return "", ""
	}
	resolved := resolveRequestRuntimeArtifactPath(path)
	if resolved == "" {
		return "", ""
	}
	if requestPathContentLooksLikeRuntimeArtifact(resolved) {
		return "trace", resolved
	}
	return "", ""
}

func requestPathHasExplicitLocator(path string) bool {
	path = normalizeRequestRuntimeArtifactPath(path)
	return filepath.IsAbs(path) ||
		strings.HasPrefix(path, "./") ||
		strings.HasPrefix(path, "../") ||
		strings.HasPrefix(path, "~/") ||
		strings.ContainsAny(path, `/\`)
}

func resolveRequestRuntimeArtifactPath(path string) string {
	path = normalizeRequestRuntimeArtifactPath(path)
	if path == "" {
		return ""
	}
	if filegeneration.IsWindowsNamedPipePath(path) {
		// os.Stat can connect to special namespaces on Windows. Metadata-only
		// request discovery must reject them lexically before any filesystem
		// operation, just like the authoritative reader below.
		return ""
	}
	resolved := path
	if strings.HasPrefix(resolved, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			resolved = filepath.Join(home, strings.TrimPrefix(resolved, "~/"))
		}
	}
	if !filepath.IsAbs(resolved) {
		if cwd, err := os.Getwd(); err == nil && cwd != "" {
			resolved = filepath.Join(cwd, resolved)
		}
	}
	resolved = filepath.Clean(resolved)
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return resolved
}

func requestPathContentLooksLikeRuntimeArtifact(path string) bool {
	buf, _, observed := readRequestRuntimeArtifactPrefix(path, 8192)
	if !observed.Initialized() || len(buf) == 0 {
		return false
	}
	switch attachment.KnownBinaryTraceFormat(buf) {
	case attachment.BinaryTraceFormatHarmonyRMQ,
		attachment.BinaryTraceFormatOHOSProfile,
		attachment.BinaryTraceFormatLinuxPerf:
		return true
	}
	raw := string(buf)
	lower := strings.ToLower(raw)
	return strings.HasPrefix(raw, "PERFILE2") ||
		strings.Contains(raw, "perf_sample:") ||
		strings.Contains(raw, "sched_switch:") ||
		strings.Contains(raw, "tracing_mark_write:") ||
		strings.Contains(raw, "# tracer:") ||
		(strings.Contains(lower, `"artifacts"`) && strings.Contains(lower, `"tracebundle"`))
}

func runtimeArtifactsForRequestPath(kind, source, resolved string) []RuntimeArtifact {
	body, bytes, observed := requestRuntimeArtifactBodyAndSize(resolved)
	known := observed.Initialized()
	if strings.EqualFold(kind, "trace") {
		out := runtimeArtifactsForSegment("trace", source, body)
		if len(out) > 0 {
			for i := range out {
				out[i].Carrier = RuntimeArtifactCarrierBundleChild
			}
			out[0].Carrier = RuntimeArtifactCarrierDirectRequestPath
			out[0].fileBytesKnown = known
			out[0].filePath, out[0].fileGeneration = resolved, observed
			out[0].Detail = appendDetail(out[0].Detail, "referenced in request")
			out[0].Bytes = bytes
			return out
		}
	}
	detail := "referenced in request"
	if strings.EqualFold(kind, "log") {
		detail = appendDetail(detail, "runtime log")
	}
	return []RuntimeArtifact{{
		Kind:           kind,
		Source:         source,
		Bytes:          bytes,
		Detail:         detail,
		Carrier:        RuntimeArtifactCarrierDirectRequestPath,
		fileBytesKnown: known,
		filePath:       resolved, fileGeneration: observed,
	}}
}

func requestRuntimeArtifactBodyAndSize(resolved string) (string, int, filegeneration.Identity) {
	resolved = strings.TrimSpace(resolved)
	if resolved == "" {
		return "", 0, filegeneration.Identity{}
	}
	data, bytes, observed := readRequestRuntimeArtifactPrefix(resolved, runtimeArtifactMetadataScanBytes+1)
	if !observed.Initialized() {
		return "", 0, filegeneration.Identity{}
	}
	if len(data) > runtimeArtifactMetadataScanBytes {
		data = data[:runtimeArtifactMetadataScanBytes]
	}
	return string(data), bytes, observed
}

// readRequestRuntimeArtifactPrefix is metadata-only intake for paths named in
// prose. It uses the same platform-safe regular-file opener as durable stores:
// Unix FIFO swaps cannot block, Windows named-pipe namespaces are rejected,
// reads are capped to the held size, and the held/path generation is re-bound
// before any bytes become a preflight or report hint.
func readRequestRuntimeArtifactPrefix(path string, limit int) ([]byte, int, filegeneration.Identity) {
	if strings.TrimSpace(path) == "" || limit <= 0 {
		return nil, 0, filegeneration.Identity{}
	}
	file, opened, err := filegeneration.OpenRegularReadOnly(path)
	if err != nil {
		return nil, 0, filegeneration.Identity{}
	}
	readBytes := opened.Size()
	if readBytes > int64(limit) {
		readBytes = int64(limit)
	}
	data, readErr := io.ReadAll(io.NewSectionReader(file, 0, readBytes))
	final, finalErr := filegeneration.FromFile(file)
	bound, bindingErr := filegeneration.FromPath(path)
	closeErr := file.Close()
	if readErr != nil || int64(len(data)) != readBytes || finalErr != nil || bindingErr != nil || closeErr != nil ||
		!opened.SameVersion(final) || !opened.SameVersion(bound) {
		return nil, 0, filegeneration.Identity{}
	}
	return data, safeInt64ToInt(opened.Size()), opened
}

type attachmentSegment struct {
	source string
	body   string
}

func attachmentSegments(body string) []attachmentSegment {
	if body == "" {
		return nil
	}
	headers := attachmentSourceHeaders(body)
	if len(headers) == 0 {
		if strings.TrimSpace(traceArtifactDetailSample(body)) == "" {
			return nil
		}
		return []attachmentSegment{{source: "(inline)", body: body}}
	}
	out := make([]attachmentSegment, 0, len(headers)+1)
	if prefix := strings.TrimSpace(body[:headers[0].start]); prefix != "" {
		out = append(out, attachmentSegment{source: "(inline)", body: body[:headers[0].start]})
	}
	for i, header := range headers {
		end := len(body)
		if i+1 < len(headers) {
			end = headers[i+1].start
		}
		if end < header.bodyStart {
			end = header.bodyStart
		}
		out = append(out, attachmentSegment{
			source: header.source,
			body:   body[header.bodyStart:end],
		})
	}
	return out
}

type attachmentSourceHeader struct {
	start     int
	bodyStart int
	source    string
}

func attachmentSourceHeaders(body string) []attachmentSourceHeader {
	const marker = "# codrax-source: "
	var headers []attachmentSourceHeader
	searchFrom := 0
	for searchFrom < len(body) {
		idx := strings.Index(body[searchFrom:], marker)
		if idx < 0 {
			break
		}
		idx += searchFrom
		if idx != 0 && body[idx-1] != '\n' {
			searchFrom = idx + len(marker)
			continue
		}
		lineEnd := strings.IndexByte(body[idx:], '\n')
		if lineEnd < 0 {
			break
		} else {
			lineEnd += idx
		}
		line := strings.TrimRight(body[idx:lineEnd], "\r")
		source := strings.TrimSpace(strings.TrimPrefix(line, marker))
		if source == "" {
			searchFrom = lineEnd
			if searchFrom < len(body) && body[searchFrom] == '\n' {
				searchFrom++
			}
			continue
		}
		bodyStart := lineEnd
		if bodyStart < len(body) && body[bodyStart] == '\n' {
			bodyStart++
		}
		headers = append(headers, attachmentSourceHeader{
			start:     idx,
			bodyStart: bodyStart,
			source:    source,
		})
		searchFrom = bodyStart
	}
	return headers
}

func runtimeArtifactsForSegment(kind, source, body string) []RuntimeArtifact {
	base := runtimeArtifactForSegment(kind, source, body)
	if !strings.EqualFold(kind, "trace") || base.Kind != "tracebundle" {
		return []RuntimeArtifact{base}
	}
	bundle, ok := parseTraceBundleMetadata(body)
	if !ok {
		return []RuntimeArtifact{base}
	}
	base.traceBundleScope = source
	base.traceBundleArtifacts = make([]hitraceconv.Artifact, 0, len(bundle.Artifacts))
	for _, artifact := range bundle.Artifacts {
		base.traceBundleArtifacts = append(base.traceBundleArtifacts, *artifact.asHitraceconvArtifact())
	}
	if bundle.Version != "" {
		base.Detail = appendDetail(base.Detail, "version="+bundle.Version)
	}
	if detail := traceBundleProviderDetail(bundle.TraceDecisions); detail != "" {
		base.Detail = appendDetail(base.Detail, detail)
	}
	if detail := traceBundleCoverageDetail("trace_db_coverage", bundle.TraceDBCoverage); detail != "" {
		base.Detail = appendDetail(base.Detail, detail)
	}
	if detail := traceBundleCoverageDetail("trace_coverage", bundle.TraceCoverage); detail != "" {
		base.Detail = appendDetail(base.Detail, detail)
	}
	if caveats := hitraceconv.ArtifactCaveatsForDisplay(hitraceconv.Artifact{Caveats: bundle.Caveats}); len(caveats) > 0 {
		base.Detail = appendDetail(base.Detail, "caveats="+joinDetailList(caveats, 3))
	}
	out := []RuntimeArtifact{base}
	seen := map[string]bool{}
	artifactByPath := traceBundleArtifactsByPath(bundle.Artifacts)
	addBundleArtifact := func(a traceBundleReportArtifact) {
		a = traceBundleArtifactWithStatFallback(source, a)
		path := strings.TrimSpace(a.Path)
		key := traceBundleArtifactPathKey(path)
		if path == "" || seen[key] {
			return
		}
		seen[key] = true
		detail := ""
		if a.Converter != "" {
			detail = appendDetail(detail, "converter="+a.Converter)
		}
		if a.PluginName != "" {
			detail = appendDetail(detail, "plugin="+a.PluginName)
		}
		artifact := a.asHitraceconvArtifact()
		if caveats := hitraceconv.ArtifactCaveatsForDisplay(*artifact); len(caveats) > 0 {
			detail = appendDetail(detail, "caveats="+joinDetailList(caveats, 3))
		}
		out = append(out, RuntimeArtifact{
			Kind:                firstNonEmpty(strings.TrimSpace(a.Type), "artifact"),
			Source:              path,
			Bytes:               safeInt64ToInt(a.Bytes),
			Detail:              detail,
			traceBundleArtifact: artifact,
			fileBytesKnown:      a.bytesKnown,
		})
	}
	if strings.TrimSpace(bundle.Systrace) != "" {
		systrace := traceBundleReportArtifact{Type: "systrace", Path: bundle.Systrace}
		if artifact, ok := artifactByPath[traceBundleArtifactPathKey(bundle.Systrace)]; ok {
			systrace = mergeTraceBundleReportArtifact(systrace, artifact)
		}
		addBundleArtifact(systrace)
	}
	for _, artifact := range bundle.Artifacts {
		addBundleArtifact(artifact)
	}
	return out
}

func traceBundleArtifactsByPath(artifacts []traceBundleReportArtifact) map[string]traceBundleReportArtifact {
	out := map[string]traceBundleReportArtifact{}
	for _, artifact := range artifacts {
		if key := traceBundleArtifactPathKey(artifact.Path); key != "" {
			out[key] = artifact
		}
	}
	return out
}

func traceBundleArtifactPathKey(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = strings.ReplaceAll(p, "\\", "/")
	p = path.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

func mergeTraceBundleReportArtifact(base, metadata traceBundleReportArtifact) traceBundleReportArtifact {
	if strings.TrimSpace(base.Type) == "" {
		base.Type = metadata.Type
	}
	if strings.TrimSpace(base.Path) == "" {
		base.Path = metadata.Path
	}
	if base.Bytes <= 0 {
		base.Bytes = metadata.Bytes
	}
	if strings.TrimSpace(base.Converter) == "" {
		base.Converter = metadata.Converter
	}
	if strings.TrimSpace(base.PluginName) == "" {
		base.PluginName = metadata.PluginName
	}
	if strings.TrimSpace(base.PluginVersion) == "" {
		base.PluginVersion = metadata.PluginVersion
	}
	if len(base.Caveats) == 0 {
		base.Caveats = metadata.Caveats
	}
	if base.Perf == nil {
		base.Perf = metadata.Perf
	}
	return base
}

func traceBundleArtifactWithStatFallback(bundleSource string, artifact traceBundleReportArtifact) traceBundleReportArtifact {
	if artifact.Bytes > 0 {
		return artifact
	}
	// The bounded regular-file reader distinguishes a genuinely observed empty
	// member from an omitted manifest size. It never performs an unbounded read.
	if _, _, id := readRequestRuntimeArtifactPrefix(traceBundleArtifactFilePath(bundleSource, artifact.Path), 1); id.Initialized() {
		artifact.Bytes = id.Size()
		artifact.bytesKnown = true
	}
	return artifact
}

func traceBundleArtifactFilePath(bundleSource, artifactPath string) string {
	artifactPath = strings.TrimSpace(artifactPath)
	if artifactPath == "" {
		return ""
	}
	if filepath.IsAbs(artifactPath) {
		return filepath.Clean(artifactPath)
	}
	bundleSource = strings.TrimSpace(bundleSource)
	if bundleSource == "" || strings.HasPrefix(bundleSource, "(") {
		return ""
	}
	dir := filepath.Dir(bundleSource)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, artifactPath)
}

func runtimeArtifactForSegment(kind, source, body string) RuntimeArtifact {
	artifactKind := kind
	detail := ""
	if strings.EqualFold(kind, "trace") {
		artifactKind, detail = traceArtifactKindAndDetail(source, body)
	}
	if strings.EqualFold(kind, "log") {
		detail = "runtime log"
	}
	return RuntimeArtifact{
		Kind:   artifactKind,
		Source: source,
		Bytes:  len(body),
		Detail: detail,
	}
}

type traceBundleReportMetadata struct {
	Version         string                           `json:"version"`
	InputPath       string                           `json:"input_path"`
	Systrace        string                           `json:"systrace"`
	Artifacts       []traceBundleReportArtifact      `json:"artifacts"`
	TraceDecisions  []traceBundleReportTraceDecision `json:"trace_provider_decisions"`
	TraceDBCoverage []traceBundleReportTraceCoverage `json:"trace_db_coverage"`
	TraceCoverage   []traceBundleReportTraceCoverage `json:"trace_coverage"`
	Caveats         []string                         `json:"caveats"`
}

type traceBundleReportArtifact struct {
	Type          string                              `json:"type"`
	Path          string                              `json:"path"`
	Bytes         int64                               `json:"bytes"`
	Converter     string                              `json:"converter"`
	PluginName    string                              `json:"plugin_name"`
	PluginVersion string                              `json:"plugin_version"`
	Perf          *hitraceconv.PerfArtifactCapability `json:"perf_capability"`
	Caveats       []string                            `json:"caveats"`
	bytesKnown    bool
}

func (artifact traceBundleReportArtifact) asHitraceconvArtifact() *hitraceconv.Artifact {
	return &hitraceconv.Artifact{
		Type: artifact.Type, Path: artifact.Path, Bytes: artifact.Bytes,
		Converter: artifact.Converter, PluginName: artifact.PluginName,
		PluginVersion: artifact.PluginVersion, Perf: artifact.Perf,
		Caveats: append([]string(nil), artifact.Caveats...),
	}
}

type traceBundleReportTraceDecision struct {
	ProviderKind    string `json:"provider_kind"`
	ProviderName    string `json:"provider_name"`
	EngineMode      string `json:"engine_mode"`
	Selected        bool   `json:"selected"`
	Attempted       bool   `json:"attempted"`
	Succeeded       bool   `json:"succeeded"`
	Fallback        bool   `json:"fallback"`
	TraceQueryReady bool   `json:"trace_query_ready"`
	Reason          string `json:"reason"`
	Caveat          string `json:"caveat"`
}

type traceBundleReportTraceCoverage struct {
	Family      string `json:"family"`
	Table       string `json:"table"`
	Found       bool   `json:"found"`
	RowsRead    int    `json:"rows_read"`
	RowsEmitted int    `json:"rows_emitted"`
	Skipped     string `json:"skipped"`
	Error       string `json:"error"`
}

func parseTraceBundleMetadata(body string) (traceBundleReportMetadata, bool) {
	if len(body) > runtimeArtifactMetadataScanBytes {
		return traceBundleReportMetadata{}, false
	}
	var bundle traceBundleReportMetadata
	if err := json.Unmarshal([]byte(body), &bundle); err != nil {
		return traceBundleReportMetadata{}, false
	}
	if strings.TrimSpace(bundle.Systrace) == "" && len(bundle.Artifacts) == 0 {
		return traceBundleReportMetadata{}, false
	}
	return bundle, true
}

func traceBundleProviderDetail(decisions []traceBundleReportTraceDecision) string {
	for _, decision := range decisions {
		if !decision.Selected && !decision.Attempted {
			continue
		}
		provider := firstNonEmpty(decision.ProviderName, decision.ProviderKind)
		if provider == "" {
			continue
		}
		detail := "trace_provider=" + provider
		if decision.EngineMode != "" {
			detail = appendDetail(detail, "engine="+decision.EngineMode)
		}
		detail = appendDetail(detail, fmt.Sprintf("trace_query_ready=%t", decision.TraceQueryReady))
		detail = appendDetail(detail, fmt.Sprintf("succeeded=%t", decision.Succeeded))
		if decision.Fallback {
			detail = appendDetail(detail, "fallback=true")
		}
		if reason := hitraceconv.CompatibilityMetadataTextForDisplay(decision.Reason); reason != "" {
			detail = appendDetail(detail, "reason="+compactDetailValue(reason))
		}
		if caveat := hitraceconv.CompatibilityMetadataTextForDisplay(decision.Caveat); caveat != "" {
			detail = appendDetail(detail, "caveat="+compactDetailValue(caveat))
		}
		return detail
	}
	return ""
}

func traceBundleCoverageDetail(label string, rows []traceBundleReportTraceCoverage) string {
	if len(rows) == 0 {
		return ""
	}
	const limit = 3
	parts := make([]string, 0, limit+1)
	for _, row := range rows {
		if len(parts) >= limit {
			break
		}
		name := firstNonEmpty(row.Family, row.Table, "unknown")
		if row.Family != "" && row.Table != "" {
			name = row.Family + "/" + row.Table
		}
		item := fmt.Sprintf("%s found=%t", compactDetailValue(name), row.Found)
		if row.RowsRead != 0 {
			item += fmt.Sprintf(" rows=%d", row.RowsRead)
		}
		if row.RowsEmitted != 0 {
			item += fmt.Sprintf(" emitted=%d", row.RowsEmitted)
		}
		if skipped := hitraceconv.CompatibilityMetadataTextForDisplay(row.Skipped); skipped != "" {
			item += " skipped=" + compactDetailValue(skipped)
		}
		if rowError := hitraceconv.CompatibilityMetadataTextForDisplay(row.Error); rowError != "" {
			item += " error=" + compactDetailValue(rowError)
		}
		parts = append(parts, item)
	}
	if len(rows) > limit {
		parts = append(parts, fmt.Sprintf("+%d more", len(rows)-limit))
	}
	return label + "=" + strings.Join(parts, "; ")
}

func joinDetailList(items []string, limit int) string {
	var clean []string
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item != "" {
			clean = append(clean, item)
		}
	}
	if len(clean) == 0 {
		return ""
	}
	if limit <= 0 || len(clean) <= limit {
		return strings.Join(clean, "; ")
	}
	return strings.Join(clean[:limit], "; ") + fmt.Sprintf("; +%d more", len(clean)-limit)
}

func safeInt64ToInt(v int64) int {
	if v <= 0 {
		return 0
	}
	maxInt := int64(^uint(0) >> 1)
	if v > maxInt {
		return int(maxInt)
	}
	return int(v)
}

func traceArtifactKindAndDetail(source, body string) (string, string) {
	p := strings.ToLower(strings.TrimSpace(source))
	sample := traceArtifactDetailSample(body)
	detail := "runtime trace"
	kind := "trace"
	switch {
	case strings.HasSuffix(p, ".tracebundle.json"):
		kind = "tracebundle"
		detail = "trace bundle metadata"
	case strings.HasSuffix(p, ".perftrace"):
		kind = "perftrace"
		detail = "perftrace text artifact"
	case strings.HasSuffix(p, ".perf.data") || filepath.Base(p) == "perf.data":
		kind = "perf_data"
		detail = "raw perf.data sidecar"
	}
	if strings.Contains(sample, "source=raw_perfdata_fallback") {
		detail = appendDetail(detail, "source=raw_perfdata_fallback")
	}
	if strings.Contains(sample, "symbolization_status=unsymbolized") {
		detail = appendDetail(detail, "symbolization_status=unsymbolized")
	}
	if strings.Contains(sample, "sample_kind=off_cpu") {
		detail = appendDetail(detail, "sample_kind=off_cpu")
	}
	if strings.Contains(sample, "cpu_known=false") {
		detail = appendDetail(detail, "cpu_known=false")
	}
	if strings.Contains(sample, "clock_confidence=assumed") {
		detail = appendDetail(detail, "clock_confidence=assumed")
	} else if strings.Contains(sample, "clock_confidence=unknown") {
		detail = appendDetail(detail, "clock_confidence=unknown")
	}
	if strings.Contains(sample, "perf_sample:") && kind == "trace" {
		kind = "perftrace"
		detail = traceArtifactRebaseDetail(detail, "runtime trace", "perftrace text artifact")
		detail = appendDetail(detail, "inline perf_sample rows")
	}
	return kind, detail
}

func traceArtifactRebaseDetail(detail, oldBase, newBase string) string {
	out := strings.TrimSpace(newBase)
	for _, part := range strings.Split(detail, ";") {
		part = strings.TrimSpace(part)
		if part == "" || strings.EqualFold(part, oldBase) || strings.EqualFold(part, newBase) {
			continue
		}
		out = appendDetail(out, part)
	}
	return out
}

func traceArtifactDetailSample(body string) string {
	if len(body) <= runtimeArtifactMetadataScanBytes {
		return body
	}
	half := runtimeArtifactMetadataScanBytes / 2
	return body[:half] + body[len(body)-half:]
}

func appendDetail(base, extra string) string {
	base = strings.TrimSpace(base)
	extra = strings.TrimSpace(extra)
	if base == "" {
		return extra
	}
	if extra == "" {
		return base
	}
	return base + "; " + extra
}

func compactDetailValue(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, "\n", " ")
	value = strings.ReplaceAll(value, "\r", " ")
	return strings.Join(strings.Fields(value), "_")
}

func escapeMarkdownTableCell(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\n", " ")
	if s == "" {
		return ""
	}
	return s
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// BuildHTML renders the already-composed markdown dump body into a
// self-contained HTML page. The source markdown remains the canonical output
// artifact; callers use this only for user-facing browser convenience.
func BuildHTML(title, markdownBody string) (string, error) {
	return preview.RenderStandaloneMarkdownHTML(title, []byte(markdownBody))
}

// HTMLPathForMarkdown returns the sibling HTML path for a markdown dump path.
func HTMLPathForMarkdown(markdownPath string) string {
	markdownPath = strings.TrimSpace(markdownPath)
	if markdownPath == "" {
		return ""
	}
	ext := filepath.Ext(markdownPath)
	if strings.EqualFold(ext, Ext) {
		return strings.TrimSuffix(markdownPath, ext) + HTMLExt
	}
	return markdownPath + HTMLExt
}

// RootCauseJSONPathForMarkdown returns the sibling sidecar path for one
// canonical Markdown answer dump.
func RootCauseJSONPathForMarkdown(markdownPath string) string {
	markdownPath = strings.TrimSpace(markdownPath)
	if markdownPath == "" {
		return ""
	}
	ext := filepath.Ext(markdownPath)
	if strings.EqualFold(ext, Ext) {
		return strings.TrimSuffix(markdownPath, ext) + RootCauseJSONExt
	}
	return markdownPath + RootCauseJSONExt
}

// HumanBytes formats a byte count for the attachment footnote.
// Coarse-grained on purpose: the dump line is informational, not a
// precise measurement.
func HumanBytes(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// PruneDir keeps the most-recent max-1 *.md files under dir (by mtime),
// reserving one slot for the incoming write. max <= 0 disables pruning.
// Matching .html and .root-causes.json siblings are removed with their .md.
// Standalone canonical root-cause files (no final transcript) count as runs,
// not garbage; only orphaned HTML is cleaned unconditionally.
func PruneDir(dir string, max int) {
	if max <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type entry struct {
		path string
		mod  time.Time
	}
	files := make([]entry, 0, len(entries))
	names := make(map[string]bool, len(entries))
	for _, e := range entries {
		names[e.Name()] = true
	}
	for _, e := range entries {
		standaloneRoot := isCanonicalDumpName(e.Name(), RootCauseJSONExt) &&
			!names[strings.TrimSuffix(e.Name(), RootCauseJSONExt)+Ext]
		if e.IsDir() || (!strings.HasSuffix(e.Name(), Ext) && !standaloneRoot) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, entry{
			path: filepath.Join(dir, e.Name()),
			mod:  info.ModTime(),
		})
	}
	pruneOrphanHTMLDumps(dir, entries, names)
	keepExisting := max - 1
	if keepExisting < 0 {
		keepExisting = 0
	}
	if len(files) <= keepExisting {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].mod.Equal(files[j].mod) {
			return files[i].path < files[j].path
		}
		return files[i].mod.Before(files[j].mod)
	})
	for i := 0; i < len(files)-keepExisting; i++ {
		if err := os.Remove(files[i].path); err != nil {
			logging.Warning("[output_dump] prune %s failed: %v", files[i].path, err)
		}
		htmlPath := HTMLPathForMarkdown(files[i].path)
		if htmlPath != "" {
			if err := os.Remove(htmlPath); err != nil && !os.IsNotExist(err) {
				logging.Warning("[output_dump] prune %s failed: %v", htmlPath, err)
			}
		}
		jsonPath := RootCauseJSONPathForMarkdown(files[i].path)
		if jsonPath != "" {
			if err := os.Remove(jsonPath); err != nil && !os.IsNotExist(err) {
				logging.Warning("[output_dump] prune %s failed: %v", jsonPath, err)
			}
		}
		if auditPath := AnswerSurfacesPathForMarkdown(files[i].path); auditPath != "" {
			if err := os.Remove(auditPath); err != nil && !os.IsNotExist(err) {
				logging.Warning("[output_dump] prune %s failed: %v", auditPath, err)
			}
		}
	}
}

func pruneOrphanHTMLDumps(dir string, entries []os.DirEntry, names map[string]bool) {
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, HTMLExt) || !isCanonicalDumpName(name, HTMLExt) {
			continue
		}
		mdName := strings.TrimSuffix(name, HTMLExt) + Ext
		if names[mdName] {
			continue
		}
		path := filepath.Join(dir, name)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			logging.Warning("[output_dump] prune %s failed: %v", path, err)
		}
	}
}

func isCanonicalDumpName(name, ext string) bool {
	if !strings.HasSuffix(name, ext) {
		return false
	}
	stem := strings.TrimSuffix(name, ext)
	if len(stem) < len("20060102-150405.000-1") {
		return false
	}
	if !allDigits(stem[0:8]) || stem[8] != '-' ||
		!allDigits(stem[9:15]) || stem[15] != '.' ||
		!allDigits(stem[16:19]) || stem[19] != '-' {
		return false
	}
	return allDigits(stem[20:])
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
