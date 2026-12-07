package tracequery

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const ViewFrameCatalog = "frame_catalog"

// FrameCatalogEntry identifies a closed Android Choreographer#doFrame by its
// physical begin line. Vsync numbers are local to one trace and can repeat.
type FrameCatalogEntry struct {
	ID              string                `json:"id"`
	Vsync           uint64                `json:"vsync"`
	TID             int                   `json:"tid"`
	ProcessID       int                   `json:"process_id,omitempty"`
	Thread          string                `json:"thread"`
	StartNS         uint64                `json:"start_ns"`
	EndNS           uint64                `json:"end_ns"`
	StartLine       int                   `json:"start_line"`
	EndLine         int                   `json:"end_line"`
	Points          []string              `json:"points,omitempty"`
	VideoOutputPath string                `json:"video_output_path,omitempty"`
	HostComposition *FrameHostComposition `json:"host_composition,omitempty"`
	PostAndWait     []FrameHandoff        `json:"post_and_wait,omitempty"`
	Mechanisms      []FrameMechanism      `json:"mechanisms,omitempty"`
	// LinkedRenderEndNS is retained for Workbench window reconstruction only.
	LinkedRenderEndNS uint64              `json:"-"`
	WorkbenchDraw     *FrameCatalogPoint  `json:"-"`
	JankMarkers       []FrameCatalogPoint `json:"-"`
	markerOwnerPID    int
}

type FrameCatalog struct {
	Frames       []FrameCatalogEntry `json:"frames"`
	PointSpans   []FrameCatalogPoint `json:"point_spans,omitempty"`
	ScannedLines int                 `json:"scanned_lines"`
	Unclosed     int                 `json:"unclosed_frames"`
}

// ClosedPhaseWallNS measures time covered by identically named markers on
// the selected callback thread. Nested markers of the same name count once.
func (c FrameCatalog) ClosedPhaseWallNS(frame FrameCatalogEntry) (map[string]int64, map[string]FrameCatalogPoint) {
	grouped := map[string][]FrameCatalogPoint{}
	for _, p := range c.PointSpans {
		if p.TID != frame.TID || p.FrameLine != frame.StartLine || p.StartNS < frame.StartNS || p.EndNS > frame.EndNS || p.EndNS <= p.StartNS {
			continue
		}
		name := frameCatalogPoint(p.Name)
		if name != "" && name != "resync" && name != "frame-rate-category" {
			grouped[name] = append(grouped[name], p)
		}
	}
	totals := make(map[string]int64, len(grouped))
	unique := make(map[string]FrameCatalogPoint)
	for name, points := range grouped {
		if len(points) == 1 {
			unique[name] = points[0]
		}
		sort.Slice(points, func(i, j int) bool { return points[i].StartNS < points[j].StartNS })
		var end uint64
		for _, p := range points {
			start := max(end, p.StartNS)
			if p.EndNS > start {
				totals[name] += int64(p.EndNS - start)
				end = p.EndNS
			}
		}
	}
	return totals, unique
}

// FrameCatalogPoint retains one observed marker interval on the physical emitter.
// FrameLine is zero for work observed outside any selected frame.
type FrameCatalogPoint struct {
	Name      string `json:"name"`
	TID       int    `json:"tid"`
	StartNS   uint64 `json:"start_ns"`
	EndNS     uint64 `json:"end_ns"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	FrameLine int    `json:"frame_line,omitempty"`
	Role      string `json:"role,omitempty"`
}

var frameCatalogDrawID = regexp.MustCompile(`(?i)(?:^|[#.: ])(?:syncAndDrawFrame|drawFrames?)\s+([0-9]+)\b`)
var workbenchDrawID = regexp.MustCompile(`(?i)(?:^|[#.: ])drawFrames?\s+([0-9]+)\b`)
var workbenchHarmonyFrameID = regexp.MustCompile(`(?i)^(?:H:)?ReceiveVsync\s+name:WM_.*?\bvsyncId:\s*([0-9]+)\b`)

type frameCatalogRender struct {
	process, tid int
	vsync        uint64
	task         FrameCatalogPoint
	points       []FrameCatalogPoint
}

// StreamFrameCatalog retains closed frames and scoped marker spans, without
// parsing scheduler events. The selection bounds apply to frame starts; a closing
// marker after the requested end still supplies the actual frame boundary.
func StreamFrameCatalog(ctx context.Context, path string, q Query) (FrameCatalog, error) {
	return streamFrameCatalog(ctx, path, q, "")
}

func StreamWorkbenchFrameCatalog(ctx context.Context, path string, q Query, platform string) (FrameCatalog, error) {
	return streamFrameCatalog(ctx, path, q, strings.ToLower(platform))
}

func streamFrameCatalog(ctx context.Context, path string, q Query, platform string) (FrameCatalog, error) {
	composite, err := tracePathRequiresCompositeIndexContext(ctx, path)
	if err != nil {
		return FrameCatalog{}, err
	}
	if composite {
		return FrameCatalog{}, fmt.Errorf("frame_catalog requires one physical trace")
	}
	if q.TargetScope == TargetScopeProcess {
		return FrameCatalog{}, fmt.Errorf("frame_catalog uses a physical tid or a literal emitter thread name")
	}
	thread := strings.TrimSpace(q.Thread)
	type openSpan struct {
		frame  *FrameCatalogEntry
		render *frameCatalogRender
		point  FrameCatalogPoint
		jit    bool
		draw   *FrameCatalogPoint
	}
	stacks := make(map[int][]openSpan)
	active := make(map[int][]*FrameCatalogEntry)
	rendering := make(map[int]*frameCatalogRender)
	processes := make(map[int]bool)
	video := frameCatalogVideo{tracks: make(map[frameVideoProducer]*frameVideoTrack), pending: make(map[int]*frameVideoTrack)}
	host := frameCatalogHost{open: make(map[int]*frameHostCycle), flushes: make(map[string][]frameHostFlush), queues: make(map[string][]frameHostAcquire)}
	hostQuery := q
	if queryBoundedTimeEnd(q) {
		hostQuery.TimeEnd += .1
	}
	var renders []*frameCatalogRender
	type frameKey struct {
		process int
		vsync   uint64
	}
	workbenchDraws := make(map[frameKey][]*FrameCatalogPoint)
	jitSpans := make(map[int][]FrameCatalogPoint)
	var result FrameCatalog
	scan, err := StreamAdmittedTraceTextLines(ctx, path, func(line AdmittedTraceTextLine) bool {
		tid, tgid, comm, ns, mark, ok := frameCatalogMarker(line.Text)
		if !ok {
			return true
		}
		if comm == "render_service" || strings.HasPrefix(mark.name, "H:FlushBuffer name: ShellAssistantAnco_") {
			host.observe(tid, comm, ns, line.Number, mark, frameCatalogInScope(hostQuery, line.Number, ns))
		}
		selected := (q.PID <= 0 || tid == q.PID) && (thread == "" || strings.EqualFold(comm, thread))
		scoped := q.PID > 0 || thread != ""
		if selected && scoped && tgid > 0 {
			processes[tgid] = true
		}
		if mark.action == "B" && processes[tgid] {
			decoder := strings.HasPrefix(comm, "VOutle")
			if (decoder || strings.HasPrefix(mark.name, "dequeueBuffer - ") || video.pending[tid] != nil) &&
				frameCatalogInScope(q, line.Number, ns) {
				video.observe(tid, tgid, ns, mark.name, decoder)
			}
		}
		var draw []string
		if !selected && rendering[tid] == nil && processes[tgid] && mark.action == "B" &&
			strings.Contains(strings.ToLower(mark.name), "drawframe") {
			draw = frameCatalogDrawID.FindStringSubmatch(mark.name)
		}
		jit := mark.action == "B" && !selected && rendering[tid] == nil && processes[tgid] &&
			strings.HasPrefix(strings.ToLower(mark.name), "jit compiling ") &&
			(q.PID <= 0 || !queryBoundedTimeEnd(q) || float64(ns)/1e9 < q.TimeEnd || len(active[q.PID]) != 0)
		if !selected && rendering[tid] == nil && len(draw) == 0 && len(stacks[tid]) == 0 && !jit {
			return true
		}
		if mark.invalidAction == traceMarkActionB || mark.invalidAction == traceMarkActionE {
			result.Unclosed += len(active[tid])
			delete(active, tid)
			delete(stacks, tid)
			delete(rendering, tid)
			return true
		}
		stack, frames := stacks[tid], active[tid]
		switch mark.action {
		case "B":
			span := openSpan{}
			if platform != "" && processes[tgid] && strings.EqualFold(comm, "RenderThread") && frameCatalogInScope(q, line.Number, ns) && strings.Contains(strings.ToLower(mark.name), "drawframe") {
				if m := workbenchDrawID.FindStringSubmatch(mark.name); m != nil {
					if id, err := strconv.ParseUint(m[1], 10, 64); err == nil {
						span.draw = &FrameCatalogPoint{Name: mark.name, TID: tid, StartNS: ns, StartLine: line.Number}
						key := frameKey{tgid, id}
						workbenchDraws[key] = append(workbenchDraws[key], span.draw)
					}
				}
			}
			inScope := selected && frameCatalogInScope(q, line.Number, ns)
			value, hasFrame := strings.CutPrefix(mark.name, "Choreographer#doFrame ")
			switch platform {
			case "harmony", "openharmony":
				hasFrame = false
				if inScope && strings.Contains(strings.ToLower(mark.name), "receivevsync") {
					if id := workbenchHarmonyFrameID.FindStringSubmatch(mark.name); len(id) == 2 {
						value, hasFrame = id[1], true
					}
				}
			case "":
			default:
				if !hasFrame {
					value, hasFrame = strings.CutPrefix(mark.name, "Choreographer::doFrame ")
				}
			}
			if len(draw) != 0 {
				if vsync, err := strconv.ParseUint(draw[1], 10, 64); err == nil {
					span.render = &frameCatalogRender{process: tgid, tid: tid, vsync: vsync,
						task: FrameCatalogPoint{Name: clampString(mark.name, 160), TID: tid, StartNS: ns, StartLine: line.Number, Role: "render"}}
					rendering[tid] = span.render
				}
			} else if jit {
				span.jit = true
				span.point = FrameCatalogPoint{Name: clampString(mark.name, 160), TID: tid, StartNS: ns, StartLine: line.Number, Role: "same_process"}
			} else if render := rendering[tid]; render != nil {
				span.point = FrameCatalogPoint{Name: clampString(mark.name, 160), TID: tid, StartNS: ns, StartLine: line.Number, Role: "render"}
			} else if hasFrame && isAllDigits(value) {
				if vsync, err := strconv.ParseUint(value, 10, 64); err == nil && inScope {
					span.frame = &FrameCatalogEntry{ID: "f" + strconv.Itoa(line.Number), Vsync: vsync, TID: tid, ProcessID: tgid, markerOwnerPID: mark.spanPID, Thread: comm, StartNS: ns, StartLine: line.Number}
					active[tid] = append(frames, span.frame)
				}
			} else if len(frames) != 0 || inScope && scoped {
				span.point = FrameCatalogPoint{Name: clampString(mark.name, 160), TID: tid, StartNS: ns, StartLine: line.Number}
				if n := len(frames); n > 0 {
					span.point.FrameLine = frames[n-1].StartLine
					if platform != "" && strings.HasPrefix(strings.ToLower(mark.name), "jank_event_sync:") {
						frames[n-1].JankMarkers = append(frames[n-1].JankMarkers, span.point)
					}
					if label := frameCatalogPoint(mark.name); label != "" {
						for _, frame := range frames {
							if len(frame.Points) < 24 {
								frame.Points = append(frame.Points, label)
							}
						}
					}
				}
			}
			stacks[tid] = append(stack, span)
		case "E":
			n := len(stack)
			if n == 0 {
				return true
			}
			span := stack[n-1]
			stacks[tid] = stack[:n-1]
			if d := span.draw; d != nil && ns > d.StartNS {
				d.EndNS, d.EndLine = ns, line.Number
			}
			if span.frame != nil {
				if ns >= span.frame.StartNS {
					span.frame.EndNS, span.frame.EndLine = ns, line.Number
					result.Frames = append(result.Frames, *span.frame)
				} else {
					result.Unclosed++
				}
				active[tid] = frames[:len(frames)-1]
			} else if span.render != nil {
				if ns > span.render.task.StartNS {
					span.render.task.EndNS, span.render.task.EndLine = ns, line.Number
					renders = append(renders, span.render)
				}
				delete(rendering, tid)
			} else if span.point.StartLine != 0 && ns >= span.point.StartNS {
				span.point.EndNS, span.point.EndLine = ns, line.Number
				if span.jit {
					if !queryBoundedTimeStart(q) || float64(ns)/1e9 > q.TimeStart {
						jitSpans[tgid] = append(jitSpans[tgid], span.point)
					}
				} else if span.point.Role == "render" {
					owner := rendering[tid]
					owner.points = append(owner.points, span.point)
				} else {
					result.PointSpans = append(result.PointSpans, span.point)
				}
			}
		}
		return true
	})
	if err != nil {
		return FrameCatalog{}, err
	}
	for _, frames := range active {
		result.Unclosed += len(frames)
	}
	result.ScannedLines = scan.ScannedLines
	linkFrameCatalogRender(&result, renders)
	for i := range result.Frames {
		frame := &result.Frames[i]
		if draws := workbenchDraws[frameKey{frame.ProcessID, frame.Vsync}]; len(draws) == 1 && draws[0].EndLine > 0 && draws[0].TID != frame.TID && draws[0].StartNS >= frame.StartNS {
			frame.WorkbenchDraw = draws[0]
		}
	}
	attachFrameMechanisms(&result, jitSpans)
	host.attach(&result, video.attach(result.Frames))
	sort.Slice(result.Frames, func(i, j int) bool { return result.Frames[i].StartLine < result.Frames[j].StartLine })
	sort.Slice(result.PointSpans, func(i, j int) bool { return result.PointSpans[i].StartLine < result.PointSpans[j].StartLine })
	return result, nil
}

func frameCatalogInScope(q Query, line int, ns uint64) bool {
	if q.LineStart > 0 || q.LineEnd > 0 {
		return line >= q.LineStart && (q.LineEnd == 0 || line <= q.LineEnd)
	}
	ts := float64(ns) / 1e9
	return (!queryBoundedTimeStart(q) || ts >= q.TimeStart) && (!queryBoundedTimeEnd(q) || ts < q.TimeEnd)
}

func linkFrameCatalogRender(result *FrameCatalog, renders []*frameCatalogRender) {
	type identity struct {
		process int
		vsync   uint64
	}
	draws := make(map[identity][]*frameCatalogRender)
	for _, render := range renders {
		key := identity{render.process, render.vsync}
		draws[key] = append(draws[key], render)
	}
	claims := make(map[*frameCatalogRender]int)
	for _, frame := range result.Frames {
		var candidates []*frameCatalogRender
		for _, draw := range draws[identity{frame.ProcessID, frame.Vsync}] {
			if draw.tid != frame.TID && draw.task.EndNS > frame.StartNS && draw.task.StartNS < frame.EndNS+50_000_000 {
				candidates = append(candidates, draw)
			}
		}
		if len(candidates) != 1 {
			for _, draw := range candidates {
				claims[draw] = -1
			}
			continue
		}
		draw := candidates[0]
		if claims[draw] != 0 {
			claims[draw] = -1
		} else {
			claims[draw] = frame.StartLine
		}
	}
	framesByLine := make(map[int]*FrameCatalogEntry, len(result.Frames))
	for i := range result.Frames {
		frame := &result.Frames[i]
		framesByLine[frame.StartLine] = frame
	}
	waitsByFrame := make(map[int][]FrameCatalogPoint)
	for _, point := range result.PointSpans {
		if point.FrameLine > 0 && postAndWaitMarker.MatchString(point.Name) {
			waitsByFrame[point.FrameLine] = append(waitsByFrame[point.FrameLine], point)
		}
	}
	for _, draw := range renders {
		if line := claims[draw]; line > 0 {
			frame := framesByLine[line]
			// Workbench indexes render tasks by their physical process and
			// looks up a wide window with the doFrame marker's owner PID.
			// On guest traces these IDs can differ. The independently observed
			// frame handoff below still describes the render thread's own work.
			if frame.markerOwnerPID > 0 && frame.markerOwnerPID == draw.process {
				frame.LinkedRenderEndNS = draw.task.EndNS
			}
			for _, wait := range waitsByFrame[line] {
				start, end := max(wait.StartNS, draw.task.StartNS), min(wait.EndNS, draw.task.EndNS)
				if frame.ProcessID > 0 && start < end && wait.StartNS >= frame.StartNS && wait.EndNS <= frame.EndNS {
					frame.PostAndWait = append(frame.PostAndWait, FrameHandoff{Wait: wait, RenderTask: draw.task, StartNS: start, EndNS: end})
				}
			}
			for _, point := range draw.points {
				point.FrameLine = line
				result.PointSpans = append(result.PointSpans, point)
			}
		}
	}
}

func frameCatalogMarker(line string) (tid int, tgid int, comm string, ns uint64, mark traceMarkParseResult, ok bool) {
	if exact, found := parseExactTraceMark(line); found {
		return exact.TID, exact.TGID, exact.Comm, exact.TimestampNS, traceMarkParseResult{action: exact.Action, spanPID: exact.SpanPID, name: exact.Name}, true
	}
	if marker, found := parseCPUUnavailableTraceMark(line); found {
		return marker.TID, marker.TGID, marker.Comm, marker.TimestampNS, traceMarkParseResult{action: marker.Action, spanPID: marker.SpanPID, name: marker.Name}, true
	}
	if !strings.Contains(line, "tracing_mark_write:") && !strings.Contains(line, "tracing_mark_write_xacct:") && !strings.Contains(line, "print:") {
		return
	}
	m := matchFtraceLine(line)
	if len(m) == 0 || !isPrintFamilyRaw(strings.TrimSuffix(strings.TrimSpace(m[6]), ":")) {
		return
	}
	fields := normalizeTraceMarkPayload(m[7])
	if !strings.HasPrefix(fields, "B|") && !strings.HasPrefix(fields, "E|") && fields != "E" && fields != "B" {
		return
	}
	tid, ok = parseFtraceHeaderTID(m[2])
	if !ok {
		return
	}
	tgid, _ = parseFtraceHeaderTID(m[3])
	ns, ok = parseTraceTimestampNanoseconds(m[5])
	return tid, tgid, strings.TrimSpace(m[1]), ns, parseTraceMarkValidated(fields), ok
}

func frameCatalogPoint(name string) string {
	switch {
	case name == "traversal", name == "postAndWait", name == "TextureView#draw()", name == "Record View#draw()":
		return name
	case strings.HasPrefix(name, "animation#action:"):
		return "animation"
	case strings.HasPrefix(name, "Choreographer#doFrame - resynced"):
		return "resync"
	case strings.HasPrefix(name, "ViewRootImpl#setFrameRateCategory"):
		return "frame-rate-category"
	case strings.HasPrefix(name, "DrawFrames setSurfaceName "):
		return "submit-surface"
	case strings.Contains(name, "relayoutWindow"):
		return "relayoutWindow"
	}
	for _, prefix := range []string{"draw-VRI[", "measure-VRI[", "layout-VRI["} {
		if tail, ok := strings.CutPrefix(name, prefix); ok {
			if window, _, closed := strings.Cut(tail, "]"); closed {
				return prefix + clampString(window, 96) + "]"
			}
		}
	}
	return ""
}
