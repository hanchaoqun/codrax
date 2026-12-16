package tool

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

type frameFrequencyInterval struct {
	CPU        int    `json:"cpu"`
	Start      int64  `json:"start_ns"`
	End        int64  `json:"end_ns"`
	Cap        int64  `json:"frequency_cap"`
	Frequency  int64  `json:"frequency"`
	Origin     string `json:"limit_origin"`
	CapLine    int64  `json:"limit_source_line"`
	OriginLine int64  `json:"limit_origin_source_line"`
}

type frameSupplyStatement struct {
	text    string
	terms   []string
	target  bool
	atCap   bool
	capOnly bool
	savedNS int64
}

func frameSupplyStatements(frame *types.WorkbenchFrameResult) []frameSupplyStatement {
	var statements []frameSupplyStatement
	for _, side := range []*types.WorkbenchFrameSide{&frame.Target, frame.Baseline} {
		target := side == &frame.Target
		if side == nil || side.Frame == nil || (target && !frame.Selection.Target.Verified) ||
			(!target && (frame.Selection.Baseline == nil || !frame.Selection.Baseline.Verified)) {
			continue
		}
		var evidence struct {
			Window       types.WorkbenchFrameRange `json:"window"`
			Participants []struct {
				TID       int `json:"thread_id"`
				Frequency struct {
					LimitSaved int64                    `json:"limit_saved_ns"`
					RampSaved  int64                    `json:"ramp_saved_ns"`
					Limit      []frameFrequencyInterval `json:"limit_intervals"`
					Active     []frameFrequencyInterval `json:"active_limit_intervals"`
					Ramp       []frameFrequencyInterval `json:"ramp_intervals"`
				} `json:"frequency"`
			} `json:"participants"`
			Observations []struct {
				Name    string `json:"root_cause"`
				ID      string `json:"root_cause_id"`
				TID     int    `json:"thread_id"`
				NS      int64  `json:"impact_duration_ns"`
				Details string `json:"evidence_details"`
			} `json:"observations"`
		}
		if json.Unmarshal(side.Facts["original_frame_supply"], &evidence) != nil {
			continue
		}
		prefix := fmt.Sprintf("帧 %d，原帧窗口 [%.9f, %.9f) s", side.Frame.ID, float64(evidence.Window.StartNS)/1e9, float64(evidence.Window.EndNS)/1e9)
		for _, p := range evidence.Participants {
			f := p.Frequency
			seen := map[string]bool{}
			for _, group := range []struct {
				rows  []frameFrequencyInterval
				atCap bool
			}{{f.Limit, true}, {f.Active, false}} {
				for _, row := range group.rows {
					if seen[row.Origin] {
						continue
					}
					seen[row.Origin] = true
					name, terms := "频率上限", []string{"限频", "频率上限", "frequency cap", "frequency limit", "throttl"}
					switch row.Origin {
					case "ipa":
						name, terms = "IPA 限频", []string{"ipa", "intelligent power allocation"}
					case "thermal":
						name, terms = "热限频", []string{"热限频", "热控", "温控", "热限制", "thermal"}
					}
					msg := fmt.Sprintf("%s，TID %d 在 CPU%d 的 Running 区间 [%.9f, %.9f) s 与%s %d kHz 重叠（上限事件 L%d）", prefix, p.TID, row.CPU, float64(row.Start)/1e9, float64(row.End)/1e9, name, row.Cap, row.CapLine)
					if row.OriginLine > 0 {
						msg += fmt.Sprintf("，类型来自 L%d", row.OriginLine)
					}
					if group.atCap {
						msg += fmt.Sprintf("，当段运行频点 %d kHz 达到该策略上限附近。该线程整个窗口限频折算 %.3f ms（各限频区间合计）", row.Frequency, float64(f.LimitSaved)/1e6)
					} else {
						msg += "。该重叠只证明上限生效"
					}
					statements = append(statements, frameSupplyStatement{msg, terms, target, group.atCap, !group.atCap, f.LimitSaved})
				}
			}
			if len(f.Ramp) > 0 && f.RampSaved > 0 {
				row := f.Ramp[0]
				msg := fmt.Sprintf("%s，TID %d 提频慢，CPU%d 的低频 Running 区间 [%.9f, %.9f) s 后观察到升频，整个窗口该线程提频慢折算 %.3f ms", prefix, p.TID, row.CPU, float64(row.Start)/1e9, float64(row.End)/1e9, float64(f.RampSaved)/1e6)
				statements = append(statements, frameSupplyStatement{msg, []string{"提频慢", "提频延迟", "升频慢", "升频延迟", "升频滞后", "提频滞后", "ramp", "delayed frequency"}, target, false, false, f.RampSaved})
			}
		}
		for _, o := range evidence.Observations {
			terms := []string{"未迁", "空闲大核", "高算力核空闲", "idle"}
			if o.ID == "cpu_higher_capacity_occupied" {
				terms = []string{"占用", "occupied", "occupancy"}
			}
			msg := fmt.Sprintf("%s，TID %d，%s，实测重叠 %.3f ms。%s", prefix, o.TID, o.Name, float64(o.NS)/1e6, o.Details)
			statements = append(statements, frameSupplyStatement{msg, terms, target, false, false, 0})
		}
	}
	return statements
}

func (s frameSupplyStatement) mentioned(text string) bool {
	return slices.ContainsFunc(s.terms, func(term string) bool { return strings.Contains(text, term) })
}

// Check denials of the target-thread interval join, independently of uncertainty
// about the governor's upstream trigger or the counterfactual frame duration.
var frameSupplyDeniedJoin = regexp.MustCompile(`(?:仍缺|缺少|缺乏|尚无|没有|未见|无法证明|不能证明)[^。；！？\n]{0,28}(?:目标|主线程|该线程)[^。；！？\n]{0,12}(?:运行片段|运行区间|running)[^。；！？\n]{0,15}(?:绑定|重叠|交叠|关联)证据`)
var frameSupplyDeniedObservedBinding = regexp.MustCompile(`(?:没有给出|缺少|尚无)[^。；！？\n]{0,12}片段级[^。；！？\n]{0,8}绑定(?:证明|证据)|(?:目标片段|运行区间)[^。；！？\n]{0,25}实际绑定未证`)

// WorkbenchFrameSupplyEvidence describes the same interval joins to the investigator and report writer.
func WorkbenchFrameSupplyEvidence(frame *types.WorkbenchFrameResult) string {
	var b strings.Builder
	if findings := frameSupplyStatements(frame); len(findings) > 0 {
		b.WriteString("The following source events are already joined to the identified thread's Running intervals. Explain the observed local mechanism and its known policy type in the answer, even below the whole-frame threshold. Use the concrete cause in the lead when explaining a supply-dominated frame. A slice-only query cannot invalidate the full-source interval join. Only the transfer to wall-clock latency or comparative causality may need further evidence.\n")
		for _, finding := range findings {
			fmt.Fprintln(&b, finding.text)
		}
	}
	return b.String()
}
