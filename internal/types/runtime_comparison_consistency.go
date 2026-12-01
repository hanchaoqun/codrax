package types

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracefence"
)

var (
	frameComparisonDirection   = regexp.MustCompile("(?i)(?:目标侧|目标帧|(?:the )?current(?: side| frame)?)\\s*(?:并未|没有|未|did not|not)?\\s*(?:变长|增长|增加|延长|更长|变短|减少|缩短|更短|grew|increased|longer|decreased|shorter)|(?:差值|delta)\\s*(?:为|is)?\\s*[:：]?\\s*[+−-]?\\d+(?:\\.\\d+)?\\s*ms\\b")
	frameComparisonNegation    = regexp.MustCompile("(?i)并未|没有|未|did not|\\bnot\\b")
	frameComparisonShorter     = regexp.MustCompile("(?i)变短|减少|缩短|更短|decreased|shorter")
	frameComparisonNumber      = regexp.MustCompile("[+−-]?\\d+(?:\\.\\d+)?")
	frameComparisonOpposite    = regexp.MustCompile("(?i)变化方向相反|opposite direction")
	frameComparisonOnly        = regexp.MustCompile("(?i)唯一.{0,28}(?:绑定|相减)|only.{0,28}(?:bound|comparab)")
	frameComparisonFlat        = regexp.MustCompile("(?i)(?:子阶段|各阶段).{0,15}(?:偏小或持平|没有增长)|基本持平甚至略快|(?:all|each) (?:sub)?phases?.{0,16}(?:flat|unchanged|shorter)")
	frameComparisonPhaseDenial = regexp.MustCompile("(?i)本身不是这帧变慢的来源|(?:the )?phase (?:itself )?did not grow")
	frameComparisonMissing     = regexp.MustCompile("(?i)(?:基线|目标).{0,25}没有同名.{0,65}(?:可供相减|缺对照)|(?:baseline|current).{0,24}(?:no matching|lacks a matched).{0,45}(?:phase|span|measurement)")
	framePhaseSleepAttribution = regexp.MustCompile("(?i)(?:因此|所以)?(?:该)?(?:增量|差异)?主要来自(?:其中)?(?:睡眠等待|sleep)[^；。！？\\r\\n]*")
	frameRoleThread            = regexp.MustCompile(`(?i)(目标|基线|target|baseline)(侧|帧| side| frame)?([ \t]*(?:的?[ \t]*(?:主线程|线程|tid)[:：=]?[ \t]*)?)([0-9]+)\b`)
	frameRoleLabel             = regexp.MustCompile(`(?i)(?:目标|基线)(?:(?:参考)?帧|[ \t]+)|(?:target|current|baseline)[ \t]+(?:reference[ \t]+)?frame`)
	frameReportID              = regexp.MustCompile(`\b[0-9]+\b`)
	frameReportThread          = regexp.MustCompile(`(?i)((?:线程|tid)[ \t]*[:：=]?[ \t]*)([0-9]+)\b`)
	frameReportInterval        = regexp.MustCompile(`([\[\(]?)([0-9]+(?:\.[0-9]+)?)([ \t]*(?:–|—|～|~|\.\.|,|，)[ \t]*)([0-9]+(?:\.[0-9]+)?)([\]\)]?)([ \t]*(?:ns|s)\b)?`)
	frameReportTime            = regexp.MustCompile(`([+−-]?[0-9]+(?:\.[0-9]+)?)[ \t]*ms\b`)
	frameReportDelta           = regexp.MustCompile(`(?i)(差值(?:为|是)?|差[ \t]*约?|delta[ \t]*(?:is)?)([ \t]*[:：]?[ \t]*)([+−-]?[0-9]+(?:\.[0-9]+)?)([ \t]*ms\b)`)
	frameWindowProseBoundary   = regexp.MustCompile(`(?i)[。！？；\n;]|\b(?:traversal|layout|measure|running|runnable|sleep|drawframes)\b|运行态|睡眠态|就绪态|差[值为]|差[ \t]+[+−-]`)
	frameTableWindowClaim      = regexp.MustCompile(`(?i)^(目标(?:侧|帧)?|基线(?:侧|帧)?|target|baseline)[ \t]+(?:tid[=:]?[ \t]*)?[0-9]+([ \t]+(?:窗口|window)[ \t]*)[0-9]+(?:\.[0-9]+)?([ \t]*ms)$`)
)

// Repair only claims whose scope can be read from an explicit frame identity,
// a bound comparison block or an unambiguous whole-window metric. The native
// operands, not the neighbouring prose, provide the replacement values.
func reconcileBoundFrameClaims(doc *AnswerDocumentV2) {
	e := doc.VerifiedTraceComparison
	if e == nil {
		return
	}
	for i := range doc.Blocks {
		block := &doc.Blocks[i]
		if block.SystemGeneratedKind != "" {
			continue
		}
		var own *TraceComparisonFact
		if block.RuntimeComparison != nil {
			own = block.RuntimeComparison.Bound
		}
		block.Text = reconcileBoundFrameProse(block.Text, own, e)
		for column, heading := range block.Columns {
			p := frameTableWindowClaim.FindStringSubmatch(heading)
			if p == nil {
				continue
			}
			seat := e.Window.Current
			if strings.HasPrefix(p[1], "基线") || strings.EqualFold(p[1], "baseline") {
				seat = e.Window.Baseline
			}
			block.Columns[column] = fmt.Sprintf("%s %d%s%.3f%s", p[1], seat.ThreadID, p[2], float64(*seat.Value)/1e6, p[3])
		}
		if own != nil {
			own.Explanation = block.Text
		}
		for at := range block.Items {
			item := &block.Items[at]
			item.Text = reconcileBoundFrameProse(item.Text, own, e)
		}
	}
}

var framePhaseOrderClaim = regexp.MustCompile("(?:缩减|缩短|减少|增加|增长|变化)(?:最多|最大)的是[ \\t]*`([^`]+)`[ \\t]*(?:[（(][^\\r\\n。；]*?[）)])?[，,][ \\t]*其次(?:是|为)[ \\t]*`([^`]+)`[ \\t]*(?:[（(][^\\r\\n。；]*?[）)])?")

func reconcileBoundFrameProse(text string, own *TraceComparisonFact, e *TraceFrameComparisonEvidence) string {
	text = framePhaseOrderClaim.ReplaceAllStringFunc(text, func(claim string) string {
		p := framePhaseOrderClaim.FindStringSubmatch(claim)
		var first, second *TraceComparisonFact
		for _, phase := range e.Phases {
			switch phase.Duration.Metric {
			case p[1]:
				first = phase.Duration
			case p[2]:
				second = phase.Duration
			}
		}
		if first == nil || second == nil || *first.Delta == 0 || (*first.Delta < 0) != (*second.Delta < 0) ||
			comparisonDeltaMagnitude(*first.Delta) >= comparisonDeltaMagnitude(*second.Delta) {
			return claim
		}
		if strictlyNestedComparisonSpan(first.Baseline, second.Baseline) && strictlyNestedComparisonSpan(first.Current, second.Current) {
			return fmt.Sprintf("外层 `%s` 的差值为 %+.3f ms，其内 `%s` 的差值为 %+.3f ms", second.Metric, float64(*second.Delta)/1e6, first.Metric, float64(*first.Delta)/1e6)
		}
		if strictlyNestedComparisonSpan(second.Baseline, first.Baseline) && strictlyNestedComparisonSpan(second.Current, first.Current) {
			return fmt.Sprintf("`%s` 的差值为 %+.3f ms，外层 `%s` 的差值为 %+.3f ms", second.Metric, float64(*second.Delta)/1e6, first.Metric, float64(*first.Delta)/1e6)
		}
		return claim
	})
	text = frameRoleThread.ReplaceAllStringFunc(text, func(claim string) string {
		p := frameRoleThread.FindStringSubmatch(claim)
		id, _ := strconv.Atoi(p[4])
		if p[3] == "" || (strings.HasSuffix(p[2], "帧") || strings.EqualFold(p[2], " frame")) && strings.TrimSpace(p[3]) == "" ||
			e.Pair.Current.TID == e.Pair.Baseline.TID || id != e.Pair.Current.TID && id != e.Pair.Baseline.TID ||
			uint64(id) == e.Pair.Current.ID || uint64(id) == e.Pair.Baseline.ID {
			return claim
		}
		current := id == e.Pair.Current.TID
		if current == (p[1] == "目标" || strings.EqualFold(p[1], "target")) {
			return claim
		}
		if p[1] == "目标" || p[1] == "基线" {
			p[1] = "基线"
			if current {
				p[1] = "目标"
			}
		} else {
			p[1] = "baseline"
			if current {
				p[1] = "target"
			}
		}
		return strings.Join(p[1:], "")
	})
	roles := frameRoleLabel.FindAllStringIndex(text, -1)
	for i := len(roles) - 1; i >= 0; i-- {
		at := roles[i]
		end := len(text)
		if i+1 < len(roles) {
			end = roles[i+1][0]
		}
		part := text[at[1]:end]
		if boundary := frameWindowProseBoundary.FindStringIndex(part); boundary != nil {
			part = part[:boundary[0]]
		}
		frame, value := e.Pair.Current, e.Window.Current
		if label := strings.ToLower(text[at[0]:at[1]]); strings.HasPrefix(label, "基线") || strings.HasPrefix(label, "baseline") {
			frame, value = e.Pair.Baseline, e.Window.Baseline
		}
		leadingID := frameReportID.FindStringIndex(part)
		if leadingID == nil || part[leadingID[0]:leadingID[1]] != strconv.FormatUint(frame.ID, 10) {
			continue
		}
		prefix := strings.Trim(strings.TrimSpace(part[:leadingID[0]]), "`# ")
		marker, _, _ := strings.Cut(frame.Marker, " ")
		if prefix != "" && !strings.EqualFold(prefix, marker) && !strings.EqualFold(prefix, "doFrame") {
			continue
		}
		local := frameReportThread.ReplaceAllString(part, fmt.Sprintf("${1}%d", frame.TID))
		local = frameReportInterval.ReplaceAllStringFunc(local, func(claim string) string {
			p := frameReportInterval.FindStringSubmatch(claim)
			if (p[1] != "" || strings.TrimSpace(p[6]) == "s") && strings.Contains(p[2], ".") && strings.Contains(p[4], ".") {
				return fmt.Sprintf("%s%.9f%s%.9f%s%s", p[1], float64(frame.StartNS)/1e9, p[3], float64(frame.EndNS)/1e9, p[5], p[6])
			}
			if (p[1] != "" || strings.TrimSpace(p[6]) == "ns") && len(p[2]) >= 10 && len(p[4]) >= 10 {
				return fmt.Sprintf("%s%d%s%d%s%s", p[1], frame.StartNS, p[3], frame.EndNS, p[5], p[6])
			}
			return claim
		})
		// Only the first elapsed measurement in an explicitly named frame
		// clause belongs to the enclosing window. Stop before other metrics.
		if at := frameReportTime.FindStringIndex(local); at != nil {
			local = local[:at[0]] + fmt.Sprintf("%.3f ms", float64(*value.Value)/1e6) + local[at[1]:]
		}
		text = text[:at[1]] + local + text[at[1]+len(part):]
	}
	var output strings.Builder
	start := 0
	for _, stop := range append(frameMeasurementSentenceEnd.FindAllStringIndex(text, -1), []int{len(text), len(text)}) {
		clause := text[start:stop[1]]
		start = stop[1]
		claims := frameReportDelta.FindAllStringSubmatchIndex(clause, 2)
		if len(claims) != 1 {
			output.WriteString(clause)
			continue
		}
		match := claims[0]
		prefix := strings.ToLower(clause[:match[0]])
		fact := own
		if fact == nil {
			if strings.Contains(prefix, "整帧") && (strings.Contains(prefix, "睡眠") || strings.Contains(prefix, "sleep")) && !strings.Contains(prefix, "traversal") {
				for _, s := range e.States {
					if s.Metric == "thread.sleep_wall_time" {
						fact = s
						break
					}
				}
			} else if strings.Contains(prefix, "整帧") && (strings.Contains(prefix, "窗口") || strings.Contains(prefix, "耗时") || strings.HasSuffix(strings.TrimSpace(prefix), "整帧")) {
				fact = e.Window
			}
		}
		if fact != nil && fact.Delta != nil && !strings.Contains(clause[match[2]:match[3]], "约") {
			number := clause[match[6]:match[7]]
			value := float64(*fact.Delta) / 1e6
			a, _ := strconv.ParseFloat(strings.ReplaceAll(number, "−", "-"), 64)
			_, fractional, _ := strings.Cut(number, ".")
			if math.Abs(a-value) > 0.5*math.Pow10(-len(fractional))+1e-9 {
				clause = clause[:match[6]] + fmt.Sprintf("%+.3f", value) + clause[match[7]:]
			}
		}
		output.WriteString(clause)
	}
	return output.String()
}

// All public duration comparisons use the same revalidated measurements.
// Keep interpretation with no identified contradiction, and remove an
// invalid sentence without asking the model to rewrite the report.
func reconcilePairedFrameReport(doc *AnswerDocumentV2) {
	facts := make(map[string]*TraceComparisonFact)
	for _, block := range doc.Blocks {
		if block.RuntimeComparison == nil || block.RuntimeComparison.Bound == nil {
			continue
		}
		fact := block.RuntimeComparison.Bound
		if fact.Status != "available" || fact.Delta == nil {
			continue
		}
		key := strings.ToLower(fact.Metric)
		previous, ok := facts[key]
		if !ok {
			facts[key] = fact
		} else if previous != nil &&
			(previous.Baseline.ID != fact.Baseline.ID || previous.Current.ID != fact.Current.ID) {
			facts[key] = nil // several occurrences are not interchangeable
		}
	}
	var phaseGrew bool
	for _, fact := range facts {
		phaseGrew = phaseGrew || fact != nil && fact.Baseline.Caliber == "closed_sync_span" &&
			fact.Metric != "Choreographer#doFrame" && *fact.Delta > 0
	}
	for i := range doc.Blocks {
		block := &doc.Blocks[i]
		if block.SystemGeneratedKind != "" {
			continue
		}
		var own *TraceComparisonFact
		if block.RuntimeComparison != nil {
			own = block.RuntimeComparison.Bound
		}
		block.Text = reconcilePairedFrameText(block.Text, own, facts, phaseGrew)
		if own != nil {
			own.Explanation = block.Text
		}
		columns := [3]int{-1, -1, -1}
		for i, name := range block.Columns {
			switch strings.ToLower(strings.TrimSpace(name)) {
			case "目标", "目标侧", "目标帧", "当前", "current", "target":
				columns[0] = i
			case "基线", "基线侧", "基线帧", "baseline":
				columns[1] = i
			case "差值", "delta":
				columns[2] = i
			}
		}
		for i := range block.Items {
			item := &block.Items[i]
			item.Text = reconcilePairedFrameText(item.Text, own, facts, phaseGrew)
			if columns[0] < 1 || columns[1] < 1 || len(item.Cells) == 0 {
				continue
			}
			metric := strings.ToLower(strings.TrimSpace(item.Cells[0]))
			fact := facts[metric]
			if fact == nil {
				continue
			}
			values := [3]int64{*fact.Current.Value, *fact.Baseline.Value, *fact.Delta}
			for n, col := range columns {
				if col > 0 && col < len(item.Cells) {
					format := "%.3f ms"
					if n == 2 {
						format = "%+.3f ms"
					}
					item.Cells[col] = fmt.Sprintf(format, float64(values[n])/1e6)
				}
			}
		}
	}
}

func reconcilePairedFrameText(text string, own *TraceComparisonFact, facts map[string]*TraceComparisonFact, phaseGrew bool) string {
	reconcile := func(sentence string) string {
		if own != nil && own.CausalStatus == "unresolved" && tracefence.PositiveFrameCausalAssertion(sentence) {
			return ""
		}
		if frameComparisonOnly.MatchString(sentence) && len(facts) > 1 {
			return ""
		}
		var named []*TraceComparisonFact
		lower := strings.ToLower(sentence)
		for metric, fact := range facts {
			if fact != nil && strings.Contains(lower, metric) {
				named = append(named, fact)
			}
		}
		if len(named) > 0 && frameComparisonMissing.MatchString(sentence) {
			return ""
		}
		if frameComparisonFlat.MatchString(sentence) {
			if len(named) == 0 && phaseGrew {
				return ""
			}
			for _, fact := range named {
				if fact.Baseline.Caliber == "closed_sync_span" && fact.Metric != "Choreographer#doFrame" && *fact.Delta > 0 {
					return ""
				}
			}
		}
		if own != nil && own.Delta != nil && frameComparisonOpposite.MatchString(sentence) {
			for _, other := range named {
				if other.Metric != own.Metric && *other.Delta != 0 && *own.Delta != 0 &&
					(*other.Delta > 0) == (*own.Delta > 0) {
					return ""
				}
			}
		}
		fact := own
		switch len(named) {
		case 1:
			fact = named[0]
		case 0:
		default:
			return sentence
		}
		if fact == nil || fact.Delta == nil {
			return sentence
		}
		if *fact.Delta > 0 && frameComparisonPhaseDenial.MatchString(sentence) {
			return ""
		}
		if fact.Baseline.Caliber == "closed_sync_span" && framePhaseSleepAttribution.MatchString(sentence) {
			sameInterval := func(a, b *TraceComparisonMeasurement) bool {
				return a.Source == b.Source && a.Generation == b.Generation && a.ThreadID == b.ThreadID &&
					a.StartNS == b.StartNS && a.EndNS == b.EndNS
			}
			sleep := facts["thread.sleep_wall_time"]
			if sleep == nil || !sameInterval(fact.Baseline, sleep.Baseline) || !sameInterval(fact.Current, sleep.Current) {
				sentence = framePhaseSleepAttribution.ReplaceAllString(sentence, "该阶段的睡眠增量缺少两侧同区间量测")
			}
		}
		for _, claim := range frameComparisonDirection.FindAllString(sentence, -1) {
			if number := frameComparisonNumber.FindString(claim); number != "" {
				value, _ := strconv.ParseFloat(strings.ReplaceAll(number, "−", "-"), 64)
				rounding := 0.5
				if _, fraction, ok := strings.Cut(number, "."); ok {
					rounding *= math.Pow10(-len(fraction))
				}
				if math.Abs(value-float64(*fact.Delta)/1e6) > rounding+1e-9 {
					return ""
				}
				continue
			}
			shorter := frameComparisonShorter.MatchString(claim)
			negated := frameComparisonNegation.MatchString(claim)
			if delta := *fact.Delta; (!shorter && (delta > 0) == negated) || (shorter && (delta < 0) == negated) {
				return ""
			}
		}
		return sentence
	}
	var out strings.Builder
	from := 0
	for _, at := range frameMeasurementSentenceEnd.FindAllStringIndex(text, -1) {
		if sentence := reconcile(text[from:at[1]]); sentence != "" {
			out.WriteString(sentence)
		} else if text[at[0]] == '\n' && out.Len() > 0 {
			out.WriteByte('\n')
		}
		from = at[1]
	}
	out.WriteString(reconcile(text[from:]))
	return strings.TrimSpace(out.String())
}
