package tracefence

// display_tables.go — UXG-1 M1 (ledger docs/design/real_trace_campaign_20260705.md
// §29.38 收敛机制 M1-M7; matrix spec info_contract_report.md §④): the remaining
// FOUR hand-copied display-token tables between the fence generator
// (internal/tool) and the HTML preview classifier (internal/preview) move into
// this leaf package, alongside the P0 fence-head table in tracefence.go.
// Both sides consume THESE constants. Enforcement (exact shape, 修复轮 F2):
// internal/preview non-test sources carry ZERO table literals (hard grep
// tripwire, uxg1_singlesource_test.go); internal/tool FUNCTIONAL emitters
// (chips, wrap atoms, action cells, column headers, H2 titles, aux markers,
// the LLM-face position word) derive from the constants, while residual
// PROSE/legend mentions are pinned per file × literal in a reasoned
// allowlist (TestUXG1ToolAuthorityKeepsNoUncountedTableLiteral); engine-
// minted render pins: internal/tool/answer_document_projection_uxg1_test.go.
//
// EVOLUTION RECORD (UXG-1, 2026-07-12) — the retired hand copies:
//   - state-mark directory: internal/preview/markdown.go
//     traceProjectionIconClass hand-switch ↔ internal/tool §24.3 form-table
//     glyph column + state-icon literals (UXG-0 D1 过程根因: five closed-set
//     tables hand-copied because preview must not import tool);
//   - action tokens: preview traceProjectionActionToken {优化点, optimization
//     point} ↔ tool action-word / mention-floor emitters;
//   - seat-channel phrases + rank badges: preview traceProjectionRankToken
//     (根因排序/邻近影响/root-cause rank/adjacent-impact + ➊..➎) ↔ tool
//     runtimeTraceProjSeatChannelWord / runtimeTraceProjBadgeGlyph — the
//     "last hand copy" UXG-0 D2 flagged;
//   - generated section headings: preview traceAuditHeadingClass ↔ tool
//     renderV2ListOrTableHeading title emitters;
//   - aux-reference markers: preview auxRefMarkers ↔ tool 树读法:/各列口径:
//     emitters (§29.9).
// Every string below is verbatim the pre-UXG-1 byte form: user-facing output
// is byte-identical; only the ownership moved.

import "strings"

// --- Table ① state-mark directory (§24.3 glyph column + PTV7 state icons +
// UXG-0 D3) -------------------------------------------------------------------
//
// One-cell state/form marks the generator emits at row heads inside the
// causal-projection fence. The preview HTML face gives each mark a 2ch
// envelope slot (v5 P0 重-1) keyed on Class; the tool §24.3 form table and the
// state-icon emitters take their glyph BYTES from the Glyph* constants.
//
// Deliberately NOT in this directory (UXG-0 D3 rulings, 2026-07-11):
//
//	⚠ — rides INSIDE composed word tokens (⚠实际Xms, ⚠跨窗); boxing it would
//	    split a word into cell fragments mid-token.
//	◇ — line-head stanza FIELD mark (◇ 邻近区段 header + legend), not a
//	    one-cell state icon slot.
//	▒ — line-head stanza field mark AND the background bar-fill character
//	    (▒▒▒░░… runs); boxing would restyle bar ink.
const (
	// RootGlyph "⊚" lives in tracefence.go (v5 P0).
	GlyphSleep          = "☾"
	GlyphRunnable       = "⧖"
	GlyphRunning        = "⚙"
	GlyphIOChain        = "⛓" // chain-channel IO/D-state family (UXR-1 §29.36②)
	GlyphOffChainDState = "⧗" // off-chain (◇/▒) D-state/IO family (UXR-1 §29.36②)
	GlyphLock           = "⊗"
	GlyphUndrillable    = "⊘" // 链止 keep-mark + flat banner head (UXG-0 D3)
	GlyphInversion      = "⇅"
	GlyphOptimization   = "✦"
	GlyphInterrupt      = "↯"
	GlyphBlindSpot      = "◌"
	GlyphNeutral        = "◦" // 中转 / 无主导态 (§24.3; the binder-wait borrow ended with ⋈)
	// GlyphBinderWait — P2a rider 件3 (ledger §29.58.2 binder 借用义专属字形
	// 裁定, 2026-07-13; the FOURTH split precedent after T4/∿/⋯-withdrawn):
	// the self/chain binder IPC-wait rows leave the ◦ neutral borrow for a
	// dedicated mark. Chosen by the ∿ four-criteria audit (census §3 first
	// choice): U+22C8 BOWTIE is EAW=N (width 1 in BOTH east-asian contexts),
	// single rune / no VS16, Mathematical Operators block (same coverage
	// argument as ∿), two-parties-meeting reads as the IPC rendezvous, and
	// zero optical collision with the existing ◌/◦/⊚/⊘/⊗ circle marks.
	GlyphBinderWait = "⋈"
	// GlyphSubordinate — P2a rider 件2b (ledger §29.58.1 b, 2026-07-13): the
	// subordinate-component connector `↳` (v5 design 双行 ↳ 先例, causal_tree
	// v5 §C.2 重-2) worn by a component row placed directly under its owning
	// seat (self binder ⊂ sleep carve) and by the deterministic optimization
	// table's member/fold cells (§29.58.2 F4). Width note: U+21B3 is
	// EAW-AMBIGUOUS (width 2 under an east-asian terminal condition) — the
	// sanctioned treatment is the ⇅/⛓/➊ precedent recorded in the tool width
	// pin (both generator and preview measure through the same go-runewidth
	// condition, so grids stay self-consistent; census F6 record).
	GlyphSubordinate = "↳"
	// GlyphBlockingWait / GlyphSpanEnvelope — XERR1-FIX 件2 (§29.104.3/.4,
	// 2026-07-15): the payload-less blocking_span basis forms leave the ⊗
	// lock family (the customer E1 lesion wore ⊗/持锁 on a span envelope).
	// ⊖ U+2296 = 阻塞等待候选 (converged wait-segment value); ⊓ U+2293 =
	// span 包络(含运行) (convergence impossible — the envelope hull, not a
	// wait). Both Mathematical Operators, EAW-Neutral, single cell.
	GlyphBlockingWait = "⊖"
	GlyphSpanEnvelope = "⊓"
	// GlyphPacing — CAL-1 件⑥b (2026-07-12; 修复轮 P3-3 勘正): the
	// cadence-idle row mark (pacing_idle / periodic_idle independent rows,
	// 件⑤ PACE-ROW). Chosen by mechanical audit: U+223F SINE WAVE is width 1
	// in BOTH east-asian contexts (non-ambiguous EAW). Honesty note: SOME
	// circle candidates are EAW-ambiguous (○ U+25CB, ⊙ U+2299) but others
	// are dual-context width-1 (◉ U+25C9 among them) — the circle family was
	// rejected on the OTHER three criteria, not on width alone: symbol-font
	// coverage, 13px legibility, and optical collision with the existing
	// ◌/◦/⊚ circle marks in this directory. ∿ additionally reads as a
	// periodic waveform (the row's semantics) and sits in the well-covered
	// Mathematical Operators block.
	GlyphPacing = "∿"

	// UserRequestInfoToken is the second info token on the output-dump 问题节
	// verbatim fence ("```text codrax-user-request", §29.61.8). Single source
	// for the outputdump minter and the preview renderer (wrap-enabled pre
	// class per the 2026-07-14 user ruling: the question block soft-wraps so
	// long customer lines are never clipped by the box edge; grid fences keep
	// no-wrap).
	UserRequestInfoToken = "codrax-user-request"
)

// StateMark is one row of the state-mark directory: the glyph byte plus the
// preview HTML face's CSS class token (trace-icon-<Class>).
type StateMark struct {
	Glyph string
	Class string
}

// StateMarks returns the closed state-mark directory. Order is stable
// (directory order = documentation order); ⛓ and ⧗ share the "io" class by
// design (same optical family, UXR-1 §29.36②).
func StateMarks() []StateMark {
	return []StateMark{
		{RootGlyph, "root"},
		{GlyphSleep, "sleep"},
		{GlyphRunnable, "runnable"},
		{GlyphRunning, "running"},
		{GlyphIOChain, "io"},
		{GlyphOffChainDState, "io"},
		{GlyphLock, "lock"},
		{GlyphUndrillable, "undrillable"},
		{GlyphInversion, "inversion"},
		{GlyphOptimization, "optimization"},
		{GlyphInterrupt, "interrupt"},
		{GlyphBlindSpot, "blind"},
		{GlyphNeutral, "neutral"},
		{GlyphPacing, "pacing"},
		{GlyphBinderWait, "binder"},
		// XERR1-FIX 件2 (§29.104.4): payload-less blocking_span basis forms.
		{GlyphBlockingWait, "blockingwait"},
		{GlyphSpanEnvelope, "spanenvelope"},
		{GlyphSubordinate, "sub"},
	}
}

// StateMarkClass resolves a rune to its directory class ("" = not a state
// mark; the caller keeps the rune on its ordinary grid path).
func StateMarkClass(r rune) string {
	for _, mark := range StateMarks() {
		if []rune(mark.Glyph)[0] == r {
			return mark.Class
		}
	}
	return ""
}

// --- Table ② action tokens ---------------------------------------------------
//
// The generator's actionable optimization word inside a causal tree: the ✦
// row action tail (zh) and the §29.36.3 mention-floor word head (zh/en). The
// preview HTML face emphasizes exactly these tokens at their original grid
// width.
const (
	ActionWordZH = "优化点"
	ActionWordEN = "optimization point"
	// ActionWordENShort is the EN action TAIL word on tree rows and metric
	// cells ("· optimize" / "optimize·<class>") — table-② family member on
	// the word-source side (UXG-1 修复轮 F5, 2026-07-12), deliberately NOT in
	// the preview emphasis closed set below: (a) restyling the bare tail word
	// would be an un-ruled display change, and (b) "optimize" is a byte
	// prefix of "optimization point" — admitting it to the prefix-matched
	// emphasis scan would shadow the longer token mid-word.
	ActionWordENShort = "optimize"
)

// ActionTokens returns the closed action-token set the preview face may
// emphasize (ActionWordENShort excluded — see its waiver note above).
func ActionTokens() []string {
	return []string{ActionWordZH, ActionWordEN}
}

// --- Table ②b the recorded-wait phrase ------------------------------------------
//
// A classified marker says one of two things about the thread that records
// it: the thread performs the work, or it is parked until other work ends. A
// row of the second kind is not an optimization point of that thread, so every
// reader cell that prints an optimization word for executed work prints this
// phrase for it instead — the same phrase in the occupancy table's group, the
// tree, the node details, the evidence index, the table section and its
// heading. One phrase per language, spelled once: every other English form
// below is derived from RecordedWaitEN, so a change of the phrase changes
// every form with it. It is not an action token: the preview emphasis set
// above does not admit it.
const (
	RecordedWaitZH = "已记录的等待"
	RecordedWaitEN = "recorded wait"
	// RecordedWaitsEN counts rows.
	RecordedWaitsEN = RecordedWaitEN + "s"
)

// The English phrase at the head of a cell or a sentence (RecordedWaitHeadEN,
// RecordedWaitsHeadEN), as the compound a chip joins to other words by "·"
// (RecordedWaitChipEN), and as a table title (SectionRecordedWaitEN).
var (
	RecordedWaitHeadEN    = englishSentenceHead(RecordedWaitEN)
	RecordedWaitsHeadEN   = englishSentenceHead(RecordedWaitsEN)
	RecordedWaitChipEN    = strings.ReplaceAll(RecordedWaitEN, " ", "-")
	SectionRecordedWaitEN = englishTitle(RecordedWaitsEN)
)

// englishSentenceHead capitalizes the first letter of an ASCII phrase.
func englishSentenceHead(phrase string) string {
	if phrase == "" {
		return phrase
	}
	return strings.ToUpper(phrase[:1]) + phrase[1:]
}

// englishTitle capitalizes the first letter of every word of an ASCII phrase.
func englishTitle(phrase string) string {
	words := strings.Fields(phrase)
	for i, word := range words {
		words[i] = englishSentenceHead(word)
	}
	return strings.Join(words, " ")
}

// --- Table ③ seat-channel phrases + rank badges (§29.36.2 / §29.27.1) ---------
//
// The channel-worded ordinal chip phrases (chip = word+#N zh, word+" #N" en;
// 通道3 背景 has NO ordinal by ruling) and the ➊..➎ TOP-5 badge family.
// runtimeTraceProjSeatChannelWord (internal/tool) is the phrase CONSUMER on
// the generator side; traceProjectionRankToken (internal/preview) is the
// classifier consumer. UXG-0 D2 called the preview copy "the phrase set's
// third hand copy and the last one allowed" — this table is that
// single-sourcing.
const (
	SeatChannelChainZH    = "根因排序"
	SeatChannelChainEN    = "root-cause rank"
	SeatChannelAdjacentZH = "邻近影响"
	SeatChannelAdjacentEN = "adjacent-impact"
)

// BadgeGlyphs returns the ➊..➎ TOP-5 badge family in seat order (index 0 =
// seat 1). §29.27.1: badges are seats 1..5 only, one dingbat block.
//
// A2 件10(b) (§29.191 BADGEVIS, 2026-07-21). EVOLUTION RECORD — ❶..❺
// (U+2776 NEGATIVE CIRCLED DIGIT family) → ➊..➎ (U+278A SANS-SERIF family):
// the U+2776 family is East-Asian-AMBIGUOUS width — a CJK terminal renders it
// 2 cells while the shared go-runewidth condition counted 1, so the rendered
// badge ate its own D5 trailing space and touched the next glyph (遮蔽,
// customer witness §29.191). U+278A..U+278E are EAW-NEUTRAL: 1 cell under
// BOTH east-asian conditions — the ambiguity class is removed at the glyph
// family, not papered over in width tables. Single mint point; every badge
// consumer (tree/self/stanza heads, detail ordinal token, preview chip
// classifier, context board feed) reads THIS table.
func BadgeGlyphs() []string {
	return []string{"➊", "➋", "➌", "➍", "➎"}
}

// --- Table ③b INV-SUPPLY compound type-word bytes (§29.61.11/.11a) -------------
//
// The supply-gap-dominant compound type word 「优先级反转候选·供给缺口主导」
// renders on the tree 行2 and the ◎ overview (internal/tool single composer
// runtimeTraceProjInversionSupplyGapCompoundWord) AND on the model-face seat-
// composition named fact (internal/context/trace_wait_evidence_summary.go,
// CR-1 dual-stage feed). The word BYTES live here so the two packages can
// never hand-mirror apart (UXG-1 M1 precedent: phrase bytes move to
// tracefence, consumers read the same constants). Face separators stay with
// the consumers (zh no-space "·" within-tag, en spaced " · ").
const (
	InversionCandidateWordZH = "优先级反转候选"
	SupplyGapDominantWordZH  = "供给缺口主导"
	SupplyGapDominantWordEN  = "supply-gap dominant"
)

// --- Table ③d chain-credential tier word family (§29.187① 四字族定案,
// 2026-07-21) ------------------------------------------------------------------
//
// THE single word source for the ⛓ seat-row credential-tier family. Every ⛓
// seat row wears exactly one of the four, ordered 强→弱: 唤醒锚定 (host→target
// typed wakeup edge is the credential) / 目标自身 (the target thread's own
// wall-clock / deterministic work) / 交集证明 (the account's interval
// intersection with the anchor windows is proven — per-segment or
// envelope-level granularity) / 成员继承 (bare thread identity inherits the
// chain seat; no interval credential). The ◎ chips and the tree-face full-word
// roots derive from these constants (词根随族 — a future word ruling lands by
// swapping the constant; the pre-§29.187 words 边锚定/自身/包络凭证/身份继承
// retired by the ruling). 词越靠后,该行数值作为已证可消除量的成色越保守.
const (
	CredentialTierWakeupAnchoredZH  = "唤醒锚定"
	CredentialTierWakeupAnchoredEN  = "wakeup-anchored"
	CredentialTierTargetSelfZH      = "目标自身"
	CredentialTierTargetSelfEN      = "target-self"
	CredentialTierIntervalProvenZH  = "交集证明"
	CredentialTierIntervalProvenEN  = "interval-proven"
	CredentialTierMemberInheritedZH = "成员继承"
	CredentialTierMemberInheritedEN = "member-inherited"
)

// --- Table ③c value-caliber word faces (QH2-B §29.79 观察续档, 2026-07-15) -----
//
// The zh CALIBER words the engine publishes NEXT TO a magnitude to state
// which account the number belongs to: 全额 (counted in full), 折算 (folded /
// converted), 下界 (lower bound), 原始 (the raw pre-fold magnitude), 计入
// (the counted post-fold share), 单次最大 (single-occurrence max). Emission
// faces: the causal-projection rows (internal/tool
// answer_document_mutation_runtime_rcr.go 行3/sub-rows) and the model-face
// seat-composition named fact (internal/context/trace_wait_evidence_summary.go).
// The bytes live here so the emitting faces, the feed imperative and the
// answer-side caliber audit (internal/orchestrator
// prose_scalar_grounding_check.go) can never hand-mirror apart (UXG-1 M1
// precedent).
//
// CaliberWordNeverPublishedZH is the QH2-B never-published near-synonym
// list: words OUTSIDE the published closed set that read like caliber words
// (witnessed: a report paraphrased 全额→满额 — value zero-loss, the caliber
// word silently swapped, and the value-membership audit had nothing to
// catch). One occurrence next to a magnitude is directly decidable (the
// engine never prints these), so the answer-side audit discloses it on the
// information lane. Extend ONLY with witnessed paraphrase neighbors; a
// structural test pins that no production emission face prints them.
const (
	CaliberWordFullZH       = "全额"
	CaliberWordFoldedZH     = "折算"
	CaliberWordLowerBoundZH = "下界"
	CaliberWordRawZH        = "原始"
	CaliberWordCountedZH    = "计入"
	CaliberWordSingleMaxZH  = "单次最大"
)

// CaliberWordFacesZH returns the published caliber-word closed set (zh).
func CaliberWordFacesZH() []string {
	return []string{
		CaliberWordFullZH, CaliberWordFoldedZH, CaliberWordLowerBoundZH,
		CaliberWordRawZH, CaliberWordCountedZH, CaliberWordSingleMaxZH,
	}
}

// CaliberWordNeverPublishedZH returns the never-published near-synonym list
// (QH2-B 词表, single point). 满额 is the witnessed 全额-paraphrase; 足额 is
// its immediate sibling. Both are grep-pinned absent from every production
// emission face.
func CaliberWordNeverPublishedZH() []string {
	return []string{"满额", "足额"}
}

// --- Table ③e impact-ruler word faces (V1-1, colleague_merge_audit §40.25
// 「词面来自 tracefence 单源」, 2026-09-03) --------------------------------------
//
// THE single display word source for the impact-ruler closed set: the word
// printed next to a magnitude to say WHICH RULER measured it — 有效归因 (the
// engine-published effective attribution), 窗口投影 (the raw window
// projection of a seat whose effective was never published), 链上累计 (the
// drill-down chain cumulative), 实际状态 (the actual-state account), and the
// ◇/▒ family word 累计(跨线程) (a cross-thread cumulative, never an on-chain
// attribution). The public sidecar wire tokens (`impact_caliber` =
// effective_attribution / window_projection) are owned by internal/types
// (TraceImpactCaliber*, AllTraceImpactCalibers); the WORDS live here so the
// crown face (internal/tool tree/rcr renderers), the LLM-facing board feed
// (internal/context) and the customer-facing sidecar evidence sentence
// (internal/analysis/tracefinding) can never hand-mirror apart — the same
// Table ⑦ shape (wire tokens stay in the owning package, words live here,
// a census pin ties them; tracefence stays a leaf: no types import). A
// structural test pins that no production face outside this file spells one
// of these words as its own literal.
const (
	ImpactCaliberEffectiveZH        = "有效归因"
	ImpactCaliberEffectiveEN        = "attribution"
	ImpactCaliberWindowProjectionZH = "窗口投影"
	ImpactCaliberWindowProjectionEN = "window projection"
	ImpactCaliberChainCumulativeZH  = "链上累计"
	ImpactCaliberChainCumulativeEN  = "chain total"
	ImpactCaliberActualStateZH      = "实际状态"
	ImpactCaliberActualStateEN      = "actual state"
	ImpactCaliberCrossThreadCumZH   = "累计(跨线程)"
	ImpactCaliberCrossThreadCumEN   = "cross-thread cum"
)

// ImpactCaliberWordFaces returns the Table ③e closed set (zh or en) — the
// hand-copy census reads this list, so a new ruler word joins the sweep by
// being added here.
func ImpactCaliberWordFaces(zh bool) []string {
	if zh {
		return []string{
			ImpactCaliberEffectiveZH, ImpactCaliberWindowProjectionZH, ImpactCaliberChainCumulativeZH,
			ImpactCaliberActualStateZH, ImpactCaliberCrossThreadCumZH,
		}
	}
	return []string{
		ImpactCaliberEffectiveEN, ImpactCaliberWindowProjectionEN, ImpactCaliberChainCumulativeEN,
		ImpactCaliberActualStateEN, ImpactCaliberCrossThreadCumEN,
	}
}

// impactCaliberRow is ONE row per public sidecar caliber token: the ruler
// word the crown face prints and the sidecar evidence phrase the customer
// reads. Keeping both on one row means a future word ruling swaps the ruler
// word and the sentence phrase in one place (they can never fork).
type impactCaliberRow struct {
	wordZH, wordEN string
	// sidecarPhrase is the 「在目标窗口内的<phrase>为 X ms」 filler; sidecarSuffix
	// trails the magnitude (the window-projection disclosure 「（未发布有效
	// 归因）」 — a raw projection is never called 有效: CROWNCAL discipline).
	sidecarPhrase, sidecarSuffix string
}

// impactCaliberRows is keyed by the public wire token strings so tracefence
// stays free of a types import (Table ⑦ pattern); the tracefence_test tie pin
// walks types.AllTraceImpactCalibers() and fails when a token has no row.
var impactCaliberRows = map[string]impactCaliberRow{
	"effective_attribution": {
		wordZH: ImpactCaliberEffectiveZH, wordEN: ImpactCaliberEffectiveEN,
		sidecarPhrase: "链上" + ImpactCaliberEffectiveZH,
	},
	"window_projection": {
		wordZH: ImpactCaliberWindowProjectionZH, wordEN: ImpactCaliberWindowProjectionEN,
		sidecarPhrase: "窗内投影占用", sidecarSuffix: "（未发布" + ImpactCaliberEffectiveZH + "）",
	},
}

// ImpactCaliberWord resolves a public sidecar caliber token to its ruler
// word. ok=false on unknown tokens: absence never guesses (fail-closed — a
// magnitude whose ruler is unknown never wears a synthesized word).
func ImpactCaliberWord(caliber string, zh bool) (string, bool) {
	row, ok := impactCaliberRows[strings.TrimSpace(caliber)]
	if !ok {
		return "", false
	}
	if zh {
		return row.wordZH, true
	}
	return row.wordEN, true
}

// SidecarImpactCaliberPhrase resolves a public sidecar caliber token to the
// customer-facing evidence-sentence phrase and trailing suffix (see
// impactCaliberRow). ok=false on unknown tokens — the binder never renders a
// bare number under an unknown ruler.
func SidecarImpactCaliberPhrase(caliber string) (phrase, suffix string, ok bool) {
	row, ok := impactCaliberRows[strings.TrimSpace(caliber)]
	if !ok {
		return "", "", false
	}
	return row.sidecarPhrase, row.sidecarSuffix, true
}

// --- Table ④ generated section headings ---------------------------------------
//
// The three deterministic H2 chapters the runtime-trace report generates; the
// preview face recognizes them as an EXACT closed set (optionally followed by
// the generator's " — <artifact>" suffix) to hang presentation wrappers on.
const (
	SectionOptimizationZH = "确定性优化点"
	SectionOptimizationEN = "Deterministic Optimization Points"
	// SectionRecordedWaitZH (and SectionRecordedWaitEN, derived beside the
	// table ②b phrase) head the sibling table of the optimization table: the
	// classified markers that record a wait.
	SectionRecordedWaitZH = RecordedWaitZH
	SectionDetailZH       = "因果投影明细(逐节点完整属性)"
	SectionDetailEN       = "Causal Projection Detail (full attributes per node)"
	SectionEvidenceZH     = "证据索引"
	SectionEvidenceEN     = "Evidence Index"
	// SectionProjectionZH/EN — UX-ANCHOR 件a (§29.61.7, 2026-07-14): the
	// projection LEAD section's H2 title joins the table-④ single source. The
	// preview lead-segment decorator (markdown_trace_lead.go) uses it as the
	// lead-scope boundary heading (E# anchor links / compact ➊..➎ badges
	// decorate ONLY between this heading and its following projection fence);
	// the tool-side title emitters (runtimeTraceCausalProjectionTitle + the
	// 对比总览/分区边界/覆盖边界 composed titles) derive from the same bytes.
	SectionProjectionZH = "Trace 因果投影"
	SectionProjectionEN = "Trace Causal Projection"
)

// SectionOptimizationTitles / SectionDetailTitles / SectionEvidenceTitles
// return the zh/en closed heading sets. The optimization set holds both
// sibling tables of classified markers — executed work and recorded waits —
// which share one presentation.
func SectionOptimizationTitles() []string {
	return []string{SectionOptimizationZH, SectionOptimizationEN, SectionRecordedWaitZH, SectionRecordedWaitEN}
}

func SectionDetailTitles() []string {
	return []string{SectionDetailZH, SectionDetailEN}
}

func SectionEvidenceTitles() []string {
	return []string{SectionEvidenceZH, SectionEvidenceEN}
}

// SectionProjectionTitles returns the projection lead-section zh/en closed
// heading set (UX-ANCHOR 件a lead-scope boundary).
func SectionProjectionTitles() []string {
	return []string{SectionProjectionZH, SectionProjectionEN}
}

// --- Table ⑥ WF-xn merge-count family words (§29.52.1, 2026-07-12) -------------
//
// The ×N semantic-overload dissolution vocabulary (裁定 §29.52.1: the same
// ×N marker carried two meanings — instance-merge count vs thread count —
// and 「×」 read as multiplication, 「–」 as minus, in arithmetic-dense
// reports). The zh data tokens now spell the count meaning out:
//
//	instance/sum form   N次(a~b)          (en n=N(a~b))
//	same-value form     N次同值           (en n=N same-value)
//	cross-thread max    N线程取最大(单项a~b) (en N-thread max(each a~b))
//	cross-window max    N次跨窗取最大(单项a~b) (en n=N cross-window max(each a~b))
//	union form          N次(a~b)union     (en n=N(a~b)union)
//
// Existing caliber words (合计(共N段,同线程) / 单次最大(a~b,共N次) …) stay
// untouched by ruling. The words below are the zh family HEADS that fuse
// with their LEADING count digits into ONE wrap atom on the tool side
// ("4次(…)" / "6线程取最大(…)" never break between the count and its word).
// Longest-first inside the shared 次 prefix (matcher returns first hit).
const (
	MergeCountCrossWindowMaxZH = "次跨窗取最大"
	MergeCountSameValueZH      = "次同值"
	MergeCountUnionZH          = "次union"
	MergeCountThreadMaxZH      = "线程取最大"
	MergeCountOccurrenceZH     = "次"
)

// MergeCountWrapAtoms returns the zh merge-count family word heads in
// matcher order (longest-first within the shared 次 prefix).
func MergeCountWrapAtoms() []string {
	return []string{
		MergeCountCrossWindowMaxZH,
		MergeCountSameValueZH,
		MergeCountUnionZH,
		MergeCountThreadMaxZH,
		MergeCountOccurrenceZH,
	}
}

// --- Table ⑤ aux-reference markers (§29.9) -------------------------------------
//
// The two auxiliary reference-block marker paragraphs the generator emits
// (ASCII colon — the engine-actual byte form, hex-verified against customer
// specimens). The preview face additionally accepts a fullwidth-colon variant
// because the §29.9 ruling text writes the markers with "：" — that variant is
// DERIVED (preview side), never a second table entry. Do NOT add other marker
// words without a new user ruling (闭集只这两个起步).
const (
	AuxTreeLegendMarker     = "树读法:"
	AuxColumnGlossaryMarker = "各列口径:"
)

// AuxRefMarkers returns the generator-emitted marker closed set.
func AuxRefMarkers() []string {
	return []string{AuxTreeLegendMarker, AuxColumnGlossaryMarker}
}

// --- Table ⑦ fix-direction attribute words (AXIOM-V2 件1 word table;
// FREQDIR-1 件1 single-source move, §29.149, 2026-07-19) ------------------------
//
// THE single display word source for the registry fix-direction closed set
// (the LabelZhRef ownership pattern — wire tokens stay verbatim, words live
// here). Moved verbatim from the tool-side table so the LLM-facing board feed
// (internal/context trace_board_summary) and the display renderer
// (internal/tool 行2 word + ◎ section heads + legend) consume the SAME
// mapping — a second hand copy would let the model-input face and the report
// face fork on a direction word (the §29.38 hand-copy disease). ok=false on
// unresolved/unknown tokens: absence never guesses (fail-open) — a seat the
// engine left unstamped never wears a synthesized direction.
func FixDirectionWord(direction string, zh bool) (string, bool) {
	switch strings.TrimSpace(direction) {
	case "scheduling_supply":
		if zh {
			return "调度供给", true
		}
		return "scheduling supply", true
	case "lock_priority":
		if zh {
			return "锁与优先级", true
		}
		return "lock & priority", true
	case "io_dependency":
		// §29.187② (修向词改名, 2026-07-21). EVOLUTION RECORD — 「IO与依赖」/
		// "IO & dependency" → 「IO/内核/依赖」/"IO / kernel / dependency": the
		// three-leg name honestly covers IO waits / kernel uninterruptible
		// waits (the proven-non-IO family) / dependency waits (binder-class);
		// the R3CR-P2-3 direction-word contradiction (proven-non-IO D seats
		// filed under an IO-named direction) dissolves at the name layer. Pure
		// rename: zero seat movement, closed-set member count unchanged
		// (§29.153 修向闭集 FREQDIR-1 单源 — every consumer reads THIS table).
		if zh {
			return "IO/内核/依赖", true
		}
		return "IO / kernel / dependency", true
	case "memory":
		if zh {
			return "内存", true
		}
		return "memory", true
	case "frequency_thermal":
		if zh {
			return "频率与热治理", true
		}
		return "frequency & thermal", true
	case "self_workload":
		if zh {
			return "自身工作量", true
		}
		return "own workload", true
	}
	return "", false
}

// --- Table ⑧ target-state lane words (prompt face) ----------------------------
//
// V3-1 (colleague_merge_audit §40.20 ③, 2026-09-03): the words the PROMPT
// faces use for the target thread's full-window scheduler-state partition
// (target_window_states: running / runnable / sleep / d_state / io_wait plus
// the sleep-side sleep_io_wait overlay). Before V3-1 the observation-ledger
// scope section, the final reader decision card, the bounded-runtime reader
// handoff and two label switches each hand-copied these words (five-table
// hand-copy disease). Every prompt consumer reads THIS table; the one sentence
// that composes them is types.FormatTargetStateAccount.
//
// Wire lanes are the engine's own JSON keys (running_ms → "running", …).
// StateLaneDState is the word of the PUBLISHED fold (non-IO D + scheduler-
// marked IO = "uninterruptible wait"); the disjoint non-IO D lane instead
// uses StateNonIODStateWord when its raw bucket is displayed. Other customer-
// face words (internal/tool typelabels / four-state line) are a separate table
// and deliberately NOT moved here.
const (
	StateLaneRunning     = "running"
	StateLaneRunnable    = "runnable"
	StateLaneSleep       = "sleep"
	StateLaneDState      = "d_state"
	StateLaneIOWait      = "io_wait"
	StateLaneSleepIOWait = "sleep_io_wait"

	// StateSchedulerMarkedQualifierZH/EN qualifies the IO-wait lane word when
	// a sentence must say WHICH IO ruler it means (the scheduler-marked
	// narrow classifier, not IO issue-to-completion closure).
	StateSchedulerMarkedQualifierZH = "调度器标记的"
	StateSchedulerMarkedQualifierEN = "scheduler-marked"

	// StateCoverageComplete / StateCoveragePartialUnaccounted are the
	// TraceTargetStateScopeAuthority.CoverageStatus wire values with a
	// dedicated word; every other status renders the unknown-coverage word.
	StateCoverageComplete           = "complete"
	StateCoveragePartialUnaccounted = "partial_unaccounted"
)

// StateLanes returns the closed lane set in partition order (five disjoint
// lanes, then the sleep-side overlay).
func StateLanes() []string {
	return []string{
		StateLaneRunning, StateLaneRunnable, StateLaneSleep,
		StateLaneDState, StateLaneIOWait, StateLaneSleepIOWait,
	}
}

// StateLaneWord returns the prompt-face word of one wire lane; ok=false for
// anything outside the closed set (callers keep their own fallback).
func StateLaneWord(lane string, zh bool) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(lane)) {
	case StateLaneRunning:
		if zh {
			return "运行", true
		}
		return "running", true
	case StateLaneRunnable:
		if zh {
			return "可运行但尚未获调度", true
		}
		return "runnable but not yet scheduled", true
	case StateLaneSleep:
		if zh {
			return "可中断睡眠", true
		}
		return "interruptible sleep", true
	case StateLaneDState:
		if zh {
			return "不可中断等待", true
		}
		return "uninterruptible wait", true
	case StateLaneIOWait:
		if zh {
			return "IO 等待", true
		}
		return "IO wait", true
	case StateLaneSleepIOWait:
		if zh {
			return "带 IO 等待标记的可中断睡眠", true
		}
		return "interruptible sleep carrying an IO-wait marker", true
	}
	return "", false
}

// StateCoverageWord returns the prompt-face word of a target-state account's
// window coverage status (bytes moved verbatim from the former
// internal/agent traceFinalReaderCoverageLabel hand copy).
func StateCoverageWord(status string, zh bool) string {
	switch strings.TrimSpace(status) {
	case StateCoverageComplete:
		if zh {
			return "覆盖完整"
		}
		return "complete coverage"
	case StateCoveragePartialUnaccounted:
		if zh {
			return "部分覆盖，仍有未计入时间"
		}
		return "partial coverage with unaccounted time"
	default:
		if zh {
			return "窗口覆盖范围未知"
		}
		return "window coverage unknown"
	}
}
