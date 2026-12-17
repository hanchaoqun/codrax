package tracequery

import (
	"regexp"
	"strings"
)

var postAndWaitMarker = regexp.MustCompile(`\bpostAndWait\b`)

// FrameHandoff records the intersection of a closed main-thread wait and its
// same-frame render task. Scheduler state determines how much of it is Sleep.
type FrameHandoff struct {
	Wait       FrameCatalogPoint `json:"wait"`
	RenderTask FrameCatalogPoint `json:"render_task"`
	StartNS    uint64            `json:"start_ns"`
	EndNS      uint64            `json:"end_ns"`
}

// FrameMechanism is an observed frame-local marker, with its emitter and lines.
type FrameMechanism struct {
	Kind string            `json:"kind"`
	Span FrameCatalogPoint `json:"span"`
}

func attachFrameMechanisms(catalog *FrameCatalog, jitSpans map[int][]FrameCatalogPoint) {
	byLine := make(map[int]*FrameCatalogEntry, len(catalog.Frames))
	for i := range catalog.Frames {
		frame := &catalog.Frames[i]
		byLine[frame.StartLine] = frame
		for _, point := range jitSpans[frame.ProcessID] {
			if point.StartNS < frame.EndNS && point.EndNS > frame.StartNS && point.EndNS > point.StartNS {
				frame.Mechanisms = append(frame.Mechanisms, FrameMechanism{Kind: "jit_compile", Span: point})
			}
		}
	}
	for _, point := range catalog.PointSpans {
		frame := byLine[point.FrameLine]
		if frame == nil || point.EndNS <= point.StartNS {
			continue
		}
		kind := ""
		if semantic, ok := traceSpanSemanticWorkClass(point.Name); ok {
			switch semantic.SemanticClass {
			case "jit_compile", "shader_compile", "gc_pause":
				kind = semantic.SemanticClass
			}
		}
		if kind == "" && strings.Contains(strings.ToLower(point.Name), "hidumper") {
			kind = "test_influenced_frame"
		}
		if kind != "" {
			frame.Mechanisms = append(frame.Mechanisms, FrameMechanism{Kind: kind, Span: point})
		}
	}
}
