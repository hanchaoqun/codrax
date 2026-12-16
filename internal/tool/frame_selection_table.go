package tool

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracefence"
	"github.com/hanchaoqun/codrax/internal/types"
)

func frameSelectionTableAvailable(rm *types.RequestModel) bool {
	return types.FrameCausalityQualifierApplicable(rm) || rm != nil && rm.NativeFrameSelection.HasVerifiedWorkbenchFrame()
}

// Input is the normalized binder output. Never use model-provided ranks,
// scopes, magnitudes or candidate IDs as reader-visible evidence.
func frameSelectionRows(report *types.TraceRootCauseReportV2, lang string) ([]string, []emitAnswerBlockItemV2) {
	zh := runtimeTraceCausalProjectionUseChinese(lang)
	columns := []string{"Rank", "Capture and query window (s)", "Subject", "Candidate", "Impact (not additive)", "Explanation"}
	if zh {
		columns = []string{"排序", "采集与查询窗口（秒）", "主体", "候选项", "影响量（不可相加）", "说明"}
	}
	rows := make([]emitAnswerBlockItemV2, 0, len(report.RootCauses))
	for _, item := range report.RootCauses {
		scope := item.ArtifactLabel
		if w := item.WindowScope; w != nil && w.QueryWindowEndTs > w.QueryWindowStartTs {
			scope = strings.TrimSpace(fmt.Sprintf("%s [%g, %g)", scope, w.QueryWindowStartTs, w.QueryWindowEndTs))
		}
		subject := item.ThreadName
		if s := item.SubjectScope; subject == "" && s != nil {
			subject = fmt.Sprintf("%s-%d", s.Member.Comm, s.Member.TID)
		}
		if subject == "" {
			subject = item.ResourceName
		}
		if subject == "" {
			subject = item.PhaseName
		}
		label := item.Summary
		if !zh {
			label = strings.ReplaceAll(string(item.Category)+" ("+item.CausalQualifier+")", "_", " ")
		}
		word, _ := tracefence.ImpactCaliberWord(item.ImpactCaliber, zh)
		if item.Category == types.TraceRootCauseComputeSupplyShortage {
			if zh {
				word = "供给折算估算下界"
			} else {
				word = "estimated supply gap lower bound"
			}
		}
		impact := fmt.Sprintf("%s %.3f ms", word, *item.ImpactSeconds*1000)
		rank := strconv.Itoa(item.Rank)
		rows = append(rows, emitAnswerBlockItemV2{ID: "rank_" + rank, Cells: []string{rank, scope, subject, label, impact, item.Description}})
	}
	return columns, rows
}

// A replacement or removal explicitly authored by the caller takes priority.
func refreshFrameSelectionTable(prev *types.AnswerDocumentV2, patch *types.AnswerDocumentV2Patch, report *types.TraceRootCauseReportV2, lang string) {
	for _, block := range prev.Blocks {
		if !block.FrameSelectionTable || slices.Contains(patch.RemoveBlockIDs, block.ID) ||
			slices.ContainsFunc(patch.ReplaceBlocks, func(b types.AnswerBlock) bool { return b.ID == block.ID }) {
			continue
		}
		patch.UnchangedBlockIDs = slices.DeleteFunc(patch.UnchangedBlockIDs, func(id string) bool { return id == block.ID })
		if len(report.RootCauses) == 0 {
			patch.RemoveBlockIDs = append(patch.RemoveBlockIDs, block.ID)
			patch.ModelBlockOrder = slices.DeleteFunc(patch.ModelBlockOrder, func(id string) bool { return id == block.ID })
			continue
		}
		columns, rows := frameSelectionRows(report, lang)
		block.Columns = columns
		block.Items = make([]types.AnswerBlockItem, len(rows))
		for i, row := range rows {
			block.Items[i] = types.AnswerBlockItem{ID: row.ID, Cells: row.Cells}
		}
		patch.ReplaceBlocks = append(patch.ReplaceBlocks, block)
	}
}
