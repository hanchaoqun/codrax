package agent

import (
	"github.com/hanchaoqun/codrax/internal/types"
)

// dynamicUnitTraceFilesAndQueryRecords is the one required unit that states,
// once, every trace file and query record the request's rows name in a
// compact spelling (R-378-7 §3 (unit)). The plan assembles it last, from the
// units it committed, and places it first in the dynamic context, after the
// head note; the builder never renders it.
var dynamicUnitTraceFilesAndQueryRecords = dynamicContextUnit{ID: "trace_files_and_query_records"}

// answerRequestTraceFileNamesake reports whether a capture's file name also
// names another existing file the answer may cite under that spelling: a
// repository-relative file or a work-directory file that is not the capture
// itself. Such a name is never used for a trace file, so a citation of it
// keeps meaning that file.
func answerRequestTraceFileNamesake(ctx *types.AgentContext) func(string, string) bool {
	if ctx == nil {
		return nil
	}
	return func(name, capture string) bool {
		return types.TraceFileNameNamesAnotherFile(name, capture, ctx.RepoRoot, ctx.WorkDir)
	}
}

// answerRequestMaterialisedAttachmentPaths lists the paths of the dispatch's
// attachment when it is not one physical source: the prepared file the
// records address stands for a capture of another path (a converted capture
// or a bundle), so neither is ever named by a file name.
func answerRequestMaterialisedAttachmentPaths(ctx *types.AgentContext) []string {
	if ctx == nil || ctx.AttachedTraceMaterial == nil || ctx.AttachedTraceMaterial.SinglePhysicalSource() {
		return nil
	}
	return []string{ctx.AttachedTraceMaterial.QueryPath(), ctx.AttachedTraceMaterial.SourcePath()}
}

// stateIdentities is phase 4 of the plan: with every unit rendered and the
// optional preview decided, the trace-file unit is assembled from the uses of
// the units the request carries and placed after the head note, where it
// precedes every row it serves. The equivalent sections move with the text
// after it. It adds nothing when no row uses a compact spelling.
func (t *answerDocDynamicTrace) stateIdentities(expanded string, relocated []finalizerEquivalentSection) (string, []finalizerEquivalentSection) {
	if t == nil || t.identity == nil {
		return expanded, relocated
	}
	uses := t.identity.Committed()
	statement := t.identity.Statement(uses)
	if t.promptBudget != nil {
		t.promptBudget.Identity = t.identity.Receipt(uses, len(statement))
	}
	t.stated = uses
	if statement == "" || t.statementAt < 0 || t.statementAt > len(expanded) {
		return expanded, relocated
	}
	inserted := statement + "\n"
	out := expanded[:t.statementAt] + inserted + expanded[t.statementAt:]
	for i := range relocated {
		if relocated[i].start >= t.statementAt {
			relocated[i].start += len(inserted)
			relocated[i].end += len(inserted)
		}
	}
	if t.keepsUnits() {
		t.units = append([]DynamicContextUnit{{Unit: string(dynamicUnitTraceFilesAndQueryRecords.ID), Text: statement}}, t.units...)
		for i := range relocated {
			if relocated[i].unit >= 0 {
				relocated[i].unit++
			}
		}
	}
	return out, relocated
}

// freezeIdentities fixes the identity table once the first request is
// planned: a later render of this dispatch (a retry hint, a validator echo, a
// repair request) compacts only what the trace-file unit stated, and answer
// ingest resolves exactly the trace file names it stated.
func (t *answerDocDynamicTrace) freezeIdentities() {
	if t == nil || t.identity == nil {
		return
	}
	t.identity.Freeze(t.stated)
	if t.ctx != nil {
		t.ctx.Mutable.SetAnswerRequestTraceFiles(t.identity.StatedTraceFiles())
	}
}
