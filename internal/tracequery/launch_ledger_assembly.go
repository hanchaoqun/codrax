package tracequery

import (
	"fmt"
	"sort"
	"strings"
)

// launch_ledger_assembly.go — HMC-04.3 slice 4: instances, phases, gaps,
// endpoints and relations from the streamed records (design §5.3–§5.5).
//
// Attribution inside one process is by the leader's own record sequence: an
// instance owns the leader-scope records (only ever minted on leader rows)
// between its anchor and the next anchor of the same protocol in the same
// generation; process-scope events belong to the generation. Across processes only exact
// tokens bind (byte-equal package, exact pid, exact completion ordinal) and
// only when structurally unique; the shell ↔ system-launch link is a time
// overlap, never identity.

// Tokens whose records belong to the generation, never to one instance.
var launchGenerationPhaseTokens = map[launchTokenID]bool{
	launchTokSpawnClearEnv:    true,
	launchTokSpawnSpawning:    true,
	launchTokSpawnPreReply:    true,
	launchTokSpawnPostReply:   true,
	launchTokMainThreadAttach: true,
	launchTokHandleLaunchApp:  true,
	launchTokPostFork:         true,
	launchTokPostZygoteFork:   true,
	launchTokZygoteInit:       true,
}

var launchNativeInstancePhaseTokens = map[launchTokenID]bool{
	launchTokAbilityTransaction: true,
	launchTokJsOnStart:          true,
	launchTokJsOnForeground:     true,
	launchTokImplForeground:     true,
	launchTokCallOnCreate:       true,
	launchTokRunPage:            true,
}

var launchProcessInstancePhaseTokens = map[launchTokenID]bool{
	launchTokBindApplication: true,
	launchTokMakeApplication: true,
}

var launchActivityPhaseTokens = map[launchTokenID]bool{
	launchTokPerformCreate:   true,
	launchTokActivityResume:  true,
	launchTokActivityPause:   true,
	launchTokActivityStop:    true,
	launchTokActivityDestroy: true,
}

type launchGenerationRecords struct {
	key launchGenerationKey
	// records of the generation in line order; leader-scope tokens are only
	// on leader rows (newRecord is the single scope gate).
	records []*launchRecord
}

type launchSegment struct {
	anchor *launchRecord
	from   int // anchor begin line (inclusive)
	to     int // next anchor begin line (exclusive); 0 = open
}

func (s launchSegment) contains(line int) bool {
	return line >= s.from && (s.to == 0 || line < s.to)
}

func launchSegments(anchors []*launchRecord) []launchSegment {
	out := make([]launchSegment, len(anchors))
	for i, a := range anchors {
		out[i] = launchSegment{anchor: a, from: a.firstPoint().Line}
		if i+1 < len(anchors) {
			out[i].to = anchors[i+1].firstPoint().Line
		}
	}
	return out
}

func launchRecordsWithToken(records []*launchRecord, id launchTokenID) []*launchRecord {
	var out []*launchRecord
	for _, r := range records {
		if r.Token == id {
			out = append(out, r)
		}
	}
	return out
}

func launchProcessInstanceID(kind launchProtocol, key launchGenerationKey, ordinal int) string {
	return fmt.Sprintf("%s:%d/g%d#%d", kind, key.HostTGID, key.Ordinal, ordinal)
}

func launchAsyncInstanceID(kind launchProtocol, r *launchRecord, ordinal int) string {
	return fmt.Sprintf("%s:%d/g%d:%d:%q:%q#%d", kind, r.Generation.HostTGID, r.Generation.Ordinal, r.PayloadPID, r.Name, r.Cookie, ordinal)
}

// launchBasisNoPresentationRecord: no exact launch protocol record states
// when a frame was presented on the display, so display_presented is never
// witnessed. The reason names no table, version or row (it is published).
const launchBasisNoPresentationRecord = "no_exact_presentation_record"

func launchNotWitnessed(kind, basis string) launchEndpoint {
	return launchEndpoint{Kind: kind, Status: launchStatusNotWitnessed, Basis: basis}
}

func launchWitnessedAt(kind, basis string, r *launchRecord, at *launchPoint) launchEndpoint {
	w := *r
	p := *at
	return launchEndpoint{Kind: kind, Status: launchStatusWitnessed, Basis: basis, At: &p, Witness: &w}
}

func (b *launchLedgerBuilder) finish() *launchLedger {
	// EOF: open sync frames and async begins keep open_at_capture_end
	// (already their default); the pairer's remaining lanes publish nothing.
	l := &launchLedger{
		TokenTableVersion: launchTokenTableVersion,
		CaptureFirst:      b.first,
		CaptureLast:       b.last,
		tsMin:             b.minTs,
		tsMax:             b.maxTs,
		LifecycleCaptured: b.sawWakeupNew,
		SwitchCaptured:    b.sawSwitch,
		Complete:          true,
		Relations:         []launchRelation{},
		Instances:         []launchInstance{},
		Generations:       []launchProcessGeneration{},
	}
	if b.stackOverflow {
		l.Complete = false
		l.Caveats = append(l.Caveats, fmt.Sprintf("launch_ledger_sync_stack_overflow=true; a thread exceeded %d unclosed begins and its exact pairing was reset", launchSyncStackCap))
	}
	if b.hostlessTokenRows > 0 {
		l.Complete = false
		l.Caveats = append(l.Caveats, fmt.Sprintf("launch_token_rows_without_host_tgid=%d; exact launch tokens on rows whose header carries no host process were not admitted", b.hostlessTokenRows))
	}
	for _, id := range b.sourceCommentOrder {
		l.SourceComments = append(l.SourceComments, *b.sourceComments[id])
	}
	sort.SliceStable(b.records, func(i, j int) bool { return b.records[i].firstPoint().Line < b.records[j].firstPoint().Line })
	gens := map[launchGenerationKey]*launchGenerationRecords{}
	var asyncRecords, rsReports, splash []*launchRecord
	for _, r := range b.records {
		switch r.Token {
		case launchTokLaunching, launchTokLaunchingActivity, launchTokLaunchCompleted, launchTokStartProc,
			launchTokStartProcess, launchTokDispatchingStart, launchTokColdAppStart,
			launchTokStartSceneFromIcon, launchTokLauncherFromIcon, launchTokInteractionLatency:
			asyncRecords = append(asyncRecords, r)
			continue
		case launchTokRSFirstFrame:
			rsReports = append(rsReports, r)
			continue
		case launchTokSplashSurface:
			splash = append(splash, r)
			continue
		}
		g := gens[r.Generation]
		if g == nil {
			g = &launchGenerationRecords{key: r.Generation}
			gens[r.Generation] = g
		}
		g.records = append(g.records, r)
	}
	a := &launchAssembly{b: b, l: l, gens: map[launchGenerationKey]*launchProcessGeneration{}, records: gens}
	keys := make([]launchGenerationKey, 0, len(gens))
	for k := range gens {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].HostTGID != keys[j].HostTGID {
			return keys[i].HostTGID < keys[j].HostTGID
		}
		return keys[i].Ordinal < keys[j].Ordinal
	})
	for _, k := range keys {
		a.assembleProcessGeneration(gens[k])
	}
	a.assembleSystemAndDesktop(asyncRecords, splash)
	a.attributeRenderServiceReports(rsReports)
	a.relateSelfReportedPackages()
	a.relateDesktopToLaunch()
	a.relateShellTimeOverlap()
	a.publish()
	return l
}

type launchAssembly struct {
	b       *launchLedgerBuilder
	l       *launchLedger
	records map[launchGenerationKey]*launchGenerationRecords
	gens    map[launchGenerationKey]*launchProcessGeneration
	insts   []*launchInstance
	// per generation: activity instances, process instances, native instances
	activities map[launchGenerationKey][]*launchInstance
	processes  map[launchGenerationKey][]*launchInstance
	natives    map[launchGenerationKey][]*launchInstance
	launches   []*launchInstance
	scenes     []*launchInstance
	// self-reported surfaces per generation (leader rows)
	selfSurfaces map[launchGenerationKey][]*launchRecord
}

// generation materializes the generation record of key (once).
func (a *launchAssembly) generation(key launchGenerationKey) *launchProcessGeneration {
	if g := a.gens[key]; g != nil {
		return g
	}
	b := a.b
	g := &launchProcessGeneration{Key: key, Derived: true}
	f := b.facts[launchTidGen{tid: key.HostTGID, ordinal: key.Ordinal}]
	var records *launchGenerationRecords
	if a.records != nil {
		records = a.records[key]
	}
	if f != nil {
		g.FirstSeen, g.LastSeen = f.firstSeen, f.lastSeen
	}
	// The specialization fact is independent of the start ladder: the first
	// leader ClearEnvHook of this generation, whatever its start kind.
	if records != nil {
		for _, r := range records.records {
			if r.Token == launchTokSpawnClearEnv {
				x := r.firstPoint()
				g.Specialization, g.SpecializationBasis = &x, string(launchTokSpawnClearEnv)
				break
			}
		}
	}
	switch {
	case f != nil && f.creation != nil:
		x := *f.creation
		g.StartKind, g.StartBasis, g.Start = launchStartCreatedInCapture, "sched_wakeup_new", &x
		g.CreatorTID, g.CreatorTGID = f.creatorTID, f.creatorTGID
	case f != nil && key.Ordinal > 1:
		g.StartKind, g.StartBasis = launchStartUnknown, "generation_began_at_"+f.boundary+"_without_creation_record"
	case !a.l.LifecycleCaptured:
		g.StartKind, g.StartBasis = launchStartUnknown, "lifecycle_creation_events_not_captured"
	case g.Specialization != nil:
		x := *g.Specialization
		g.StartKind, g.StartBasis, g.Start = launchStartPoolSpecialized, string(launchTokSpawnClearEnv), &x
	default:
		g.StartKind, g.StartBasis = launchStartExistedBefore, "present_without_creation_record"
	}
	if g.Specialization != nil {
		// The spawn-pool wait: creation → specialization. Only a creation
		// row inside the capture witnesses its begin.
		var fork *launchPoint
		beginRef := "generation_start:" + g.StartBasis
		if g.StartKind == launchStartCreatedInCapture {
			fork = g.Start
		}
		g.DerivedIntervals = append(g.DerivedIntervals, launchDerivedBetween(launchIntervalForkToSpecialization, beginRef, string(launchTokSpawnClearEnv)+":begin", fork, g.Specialization))
	}
	switch {
	case f != nil && f.death != nil:
		x := *f.death
		g.EndKind, g.EndBasis, g.End = launchEndDiedInCapture, "sched_switch_prev_state_dead", &x
	case b.facts[launchTidGen{tid: key.HostTGID, ordinal: key.Ordinal + 1}] != nil:
		g.EndKind, g.EndBasis = launchEndUnknown, "superseded_without_exit_record"
	case !a.l.SwitchCaptured:
		g.EndKind, g.EndBasis = launchEndUnknown, "scheduler_switch_not_captured"
	default:
		g.EndKind, g.EndBasis = launchEndAliveAtCaptureEnd, "no_exit_record_in_capture"
	}
	g.NamespaceBasis = launchNamespaceNoEmission
	if f != nil && len(f.payloadPIDs) > 0 {
		var foreign []int
		for p := range f.payloadPIDs {
			if p != key.HostTGID {
				foreign = append(foreign, p)
			}
		}
		sort.Ints(foreign)
		switch {
		case len(foreign) == 0:
			g.NamespacePID, g.NamespaceBasis = key.HostTGID, launchNamespaceSame
		case len(foreign) == 1 && !f.payloadPIDs[key.HostTGID]:
			pm := b.ns.process[foreign[0]]
			if pm != nil && !pm.Ambiguous && pm.HostTGID == key.HostTGID {
				g.NamespacePID, g.NamespaceBasis = foreign[0], launchNamespaceUnique
			} else {
				g.NamespaceBasis, g.NamespaceCandidates = launchNamespaceAmbiguous, foreign
			}
		default:
			g.NamespaceBasis, g.NamespaceCandidates = launchNamespaceAmbiguous, foreign
		}
	}
	if f != nil {
		for _, run := range f.names.runs {
			g.Names = append(g.Names, ThreadNameObservation{Comm: run.comm, FirstLine: run.firstLine, FirstTs: run.firstTs, LastLine: run.lastLine, LastTs: run.lastTs})
		}
		for _, name := range f.names.headerNames {
			g.Names = append(g.Names, name)
		}
		if f.names.overflow || len(g.Names) > threadDisplayPublishedNameCap {
			g.NamesTruncated = true
			if len(g.Names) > threadDisplayPublishedNameCap {
				g.Names = g.Names[:threadDisplayPublishedNameCap]
			}
		}
	}
	a.gens[key] = g
	return g
}

func (a *launchAssembly) addInstance(inst *launchInstance) {
	if inst.Endpoints == nil {
		inst.Endpoints = []launchEndpoint{}
	}
	inst.Visibility, inst.Derived = launchVisibilityStandardRow, true
	a.insts = append(a.insts, inst)
	a.generation(inst.Generation)
}

func (a *launchAssembly) assembleProcessGeneration(g *launchGenerationRecords) {
	if a.activities == nil {
		a.activities = map[launchGenerationKey][]*launchInstance{}
		a.processes = map[launchGenerationKey][]*launchInstance{}
		a.natives = map[launchGenerationKey][]*launchInstance{}
		a.selfSurfaces = map[launchGenerationKey][]*launchRecord{}
	}
	key := g.key
	hlas := launchSegments(launchRecordsWithToken(g.records, launchTokHandleLaunchAbility))
	exts := launchSegments(launchRecordsWithToken(g.records, launchTokExtensionTransaction))
	atms := launchSegments(launchRecordsWithToken(g.records, launchTokActivityThreadMain))
	acts := launchSegments(launchRecordsWithToken(g.records, launchTokActivityStart))
	a.selfSurfaces[key] = launchRecordsWithToken(g.records, launchTokSelfSurface)
	if len(hlas)+len(exts)+len(atms)+len(acts) == 0 {
		return
	}
	gen := a.generation(key)
	inSegment := func(segs []launchSegment, r *launchRecord) int {
		line := r.firstPoint().Line
		for i, s := range segs {
			if s.contains(line) {
				return i
			}
		}
		return -1
	}
	// Generation-level phases and process-scope events.
	for _, r := range g.records {
		if launchGenerationPhaseTokens[r.Token] {
			gen.Phases = append(gen.Phases, *r)
		}
	}
	for _, r := range g.records {
		if r.tok != nil && r.tok.Role == launchRoleEvent && r.tok.Scope == launchScopeProcess {
			if len(gen.Events) >= launchGenerationEvents {
				gen.EventsTruncated++
				continue
			}
			gen.Events = append(gen.Events, *r)
		}
	}
	sort.SliceStable(gen.Events, func(i, j int) bool { return gen.Events[i].firstPoint().Line < gen.Events[j].firstPoint().Line })

	// Native abilities.
	var generationApp *launchRecord
	for _, r := range g.records {
		if r.Token == launchTokHandleLaunchApp {
			generationApp = r
			break
		}
	}
	for i, seg := range hlas {
		inst := &launchInstance{Kind: launchProtocolNativeAbility, Generation: key, Ordinal: i + 1, Bundle: seg.anchor.Bundle, Anchor: *seg.anchor}
		inst.ID = launchProcessInstanceID(inst.Kind, key, inst.Ordinal)
		inst.GenerationPhases = "own"
		if i > 0 {
			inst.GenerationPhases = "first_launch_of_generation"
		}
		var transaction, vsync *launchRecord
		for _, r := range g.records {
			if r == seg.anchor || !seg.contains(r.firstPoint().Line) {
				continue
			}
			switch {
			case launchNativeInstancePhaseTokens[r.Token]:
				inst.Phases = append(inst.Phases, *r)
				if r.Token == launchTokAbilityTransaction && transaction == nil {
					transaction = r
				}
			case r.Token == launchTokReceiveVsyncWM && vsync == nil:
				vsync = r
			}
		}
		if vsync != nil {
			inst.Endpoints = append(inst.Endpoints, launchWitnessedAt(launchEndpointNativeWindowFirstDraw, "first_leader_window_vsync_in_instance_segment", vsync, vsync.Begin))
		} else {
			inst.Endpoints = append(inst.Endpoints, launchNotWitnessed(launchEndpointNativeWindowFirstDraw, "no_leader_window_vsync_in_instance_segment"))
		}
		inst.DerivedPhases = launchNativeDerivedPhases(gen, i, generationApp, seg.anchor, transaction, vsync)
		inst.Gaps = launchUnattributedGaps(inst.Anchor, inst.Phases)
		a.addInstance(inst)
		a.natives[key] = append(a.natives[key], inst)
	}
	for i, seg := range exts {
		inst := &launchInstance{Kind: launchProtocolNativeExtension, Generation: key, Ordinal: i + 1, Anchor: *seg.anchor, Bundle: seg.anchor.Bundle}
		inst.ID = launchProcessInstanceID(inst.Kind, key, inst.Ordinal)
		inst.Endpoints = append(inst.Endpoints,
			launchNotWitnessed(launchEndpointDisplayPresented, launchBasisNoPresentationRecord),
			launchNotWitnessed(launchEndpointInteractive, "no_interactive_token_for_protocol"))
		a.addInstance(inst)
	}

	// Container processes and their activities.
	firstActivityLine := 0
	if len(acts) > 0 {
		firstActivityLine = acts[0].from
	}
	for i, seg := range atms {
		inst := &launchInstance{Kind: launchProtocolContainerProcess, Generation: key, Ordinal: i + 1, Anchor: *seg.anchor}
		inst.ID = launchProcessInstanceID(inst.Kind, key, inst.Ordinal)
		for _, r := range g.records {
			if r == seg.anchor || !seg.contains(r.firstPoint().Line) {
				continue
			}
			if launchProcessInstancePhaseTokens[r.Token] {
				inst.Phases = append(inst.Phases, *r)
			}
			if r.Token == launchTokDoFrame && (firstActivityLine == 0 || r.firstPoint().Line < firstActivityLine) {
				inst.PreActivityFrames++
			}
		}
		inst.Gaps = launchUnattributedGaps(inst.Anchor, inst.Phases)
		a.addInstance(inst)
		a.processes[key] = append(a.processes[key], inst)
	}
	classCount := map[string]int{}
	activityClass := make([]string, len(acts))
	for i, seg := range acts {
		for _, r := range g.records {
			if r.Token == launchTokPerformCreate && seg.contains(r.firstPoint().Line) {
				activityClass[i] = r.Class
				break
			}
		}
		if activityClass[i] != "" {
			classCount[activityClass[i]]++
		}
	}
	selfPackages := map[string]bool{}
	for _, r := range a.selfSurfaces[key] {
		selfPackages[r.Package] = true
	}
	for i, seg := range acts {
		inst := &launchInstance{Kind: launchProtocolContainerApp, Generation: key, Ordinal: i + 1, Anchor: *seg.anchor, Class: activityClass[i]}
		inst.ID = launchProcessInstanceID(inst.Kind, key, inst.Ordinal)
		if p := inSegment(atms, seg.anchor); p >= 0 {
			inst.ParentID = launchProcessInstanceID(launchProtocolContainerProcess, key, p+1)
			a.l.Relations = append(a.l.Relations, launchRelation{Basis: launchRelationSameGeneration, From: inst.ID, To: inst.ParentID, Exact: true})
		}
		var resume, frame, interactive *launchRecord
		for _, r := range g.records {
			if r == seg.anchor || !seg.contains(r.firstPoint().Line) {
				continue
			}
			switch {
			case launchActivityPhaseTokens[r.Token]:
				inst.Phases = append(inst.Phases, *r)
				if r.Token == launchTokActivityResume && resume == nil {
					resume = r
				}
			case r.Token == launchTokDoFrame && resume != nil && frame == nil:
				frame = r
			case r.Token == launchTokReportFullyDrawn && interactive == nil:
				interactive = r
			}
		}
		switch {
		case resume == nil:
			inst.Endpoints = append(inst.Endpoints, launchNotWitnessed(launchEndpointAppFirstFrame, "no_activity_resume_in_instance_segment"))
		case frame == nil:
			inst.Endpoints = append(inst.Endpoints, launchNotWitnessed(launchEndpointAppFirstFrame, "no_leader_frame_callback_after_resume_in_instance_segment"))
		default:
			inst.Endpoints = append(inst.Endpoints, launchWitnessedAt(launchEndpointAppFirstFrame, "first_leader_frame_callback_after_resume_in_instance_segment", frame, frame.Begin))
		}
		inst.Endpoints = append(inst.Endpoints, a.firstContentDraw(key, inst, seg, classCount, selfPackages))
		inst.Endpoints = append(inst.Endpoints, launchNotWitnessed(launchEndpointDisplayPresented, launchBasisNoPresentationRecord))
		if interactive != nil {
			inst.Endpoints = append(inst.Endpoints, launchWitnessedAt(launchEndpointInteractive, "leader_interactive_token_in_instance_segment", interactive, interactive.Begin))
		} else {
			inst.Endpoints = append(inst.Endpoints, launchNotWitnessed(launchEndpointInteractive, "no_interactive_token"))
		}
		inst.Gaps = launchUnattributedGaps(inst.Anchor, inst.Phases)
		a.addInstance(inst)
		a.activities[key] = append(a.activities[key], inst)
	}
}

// firstContentDraw binds the app's self-reported surface to one activity
// (Q2): the class token is byte-equal to the activity's performCreate class,
// that class is unique among the generation's activities, and the generation
// self-reports exactly one package. Anything weaker is not a witness.
func (a *launchAssembly) firstContentDraw(key launchGenerationKey, inst *launchInstance, seg launchSegment, classCount map[string]int, selfPackages map[string]bool) launchEndpoint {
	if inst.Class == "" {
		return launchNotWitnessed(launchEndpointAppFirstContentDraw, "no_perform_create_class_in_instance_segment")
	}
	var draw *launchRecord
	for _, r := range a.selfSurfaces[key] {
		if r.Class == inst.Class && r.firstPoint().Line > seg.from {
			draw = r
			break
		}
	}
	if draw == nil {
		return launchNotWitnessed(launchEndpointAppFirstContentDraw, "no_self_reported_surface_with_activity_class")
	}
	if classCount[inst.Class] != 1 || len(selfPackages) != 1 {
		return launchEndpoint{Kind: launchEndpointAppFirstContentDraw, Status: launchStatusAmbiguous, Basis: "self_reported_surface_not_structurally_unique_in_generation"}
	}
	return launchWitnessedAt(launchEndpointAppFirstContentDraw, "self_reported_surface_exact_class_unique_in_generation", draw, draw.Begin)
}

// launchUnattributedGaps lists the intervals inside an instance's own closed
// records that no record covers. They are never attributed, summed or used
// to extend a measured record.
func launchUnattributedGaps(anchor launchRecord, phases []launchRecord) []launchGap {
	type iv struct{ b, e launchPoint }
	var ivs []iv
	add := func(r launchRecord) {
		if r.Completion == launchCompletionClosed && r.Begin != nil && r.End != nil {
			ivs = append(ivs, iv{*r.Begin, *r.End})
		}
	}
	add(anchor)
	for _, p := range phases {
		add(p)
	}
	if len(ivs) == 0 {
		return nil
	}
	sort.Slice(ivs, func(i, j int) bool { return ivs[i].b.Line < ivs[j].b.Line })
	var gaps []launchGap
	cur := ivs[0]
	for _, x := range ivs[1:] {
		if x.b.Ts > cur.e.Ts {
			b, e := cur.e, x.b
			gaps = append(gaps, launchGap{Begin: b, End: e, Duration: launchDurationBetween(&b, &e), Attribution: "unattributed", Derived: true})
			cur = x
			continue
		}
		if x.e.Ts > cur.e.Ts {
			cur.e = x.e
		}
	}
	return gaps
}

// launchIntervalForkToSpecialization is the generation-level derived
// interval from the creation row to the specialization row.
const launchIntervalForkToSpecialization = "fork_to_specialization"

// launchDerivedBetween derives one interval from two exact anchor points.
func launchDerivedBetween(id, beginRef, endRef string, begin, end *launchPoint) launchDerivedPhase {
	p := launchDerivedPhase{ID: id, BeginRef: beginRef, EndRef: endRef, Derived: true}
	if begin != nil {
		x := *begin
		p.Begin = &x
	}
	if end != nil {
		x := *end
		p.End = &x
	}
	switch {
	case begin != nil && end != nil && end.Ts >= begin.Ts:
		p.Status, p.Duration = launchStatusWitnessed, launchDurationBetween(begin, end)
	case begin != nil && end != nil:
		// Both anchors witnessed but out of order: no phase is derived.
		p.Status = "end_precedes_begin"
	case begin == nil && end == nil:
		p.Status = launchStatusNotWitnessed
	case begin == nil:
		p.Status = "begin_not_witnessed"
	default:
		p.Status = "end_not_witnessed"
	}
	return p
}

// launchNativeDerivedPhases publishes the first four official L1 phases and
// the start of the fifth, each bounded by exact anchor references.
// process_create begins at the generation's specialization whenever one
// exists (every start kind), else at an in-capture creation row; the
// creation → specialization wait is the generation's own derived interval.
func launchNativeDerivedPhases(gen *launchProcessGeneration, ordinalIndex int, app, ability, transaction, vsync *launchRecord) []launchDerivedPhase {
	mk := launchDerivedBetween
	endOf := func(r *launchRecord) *launchPoint {
		// A sync record has an end only when it closed (cut, reset and
		// rolled-back records keep End nil).
		if r == nil {
			return nil
		}
		return r.End
	}
	beginOf := func(r *launchRecord) *launchPoint {
		if r == nil {
			return nil
		}
		return r.Begin
	}
	var out []launchDerivedPhase
	if ordinalIndex == 0 {
		var x *launchPoint
		beginRef := "generation_start:" + gen.StartBasis
		switch {
		case gen.Specialization != nil:
			x, beginRef = gen.Specialization, string(launchTokSpawnClearEnv)+":begin"
		case gen.StartKind == launchStartCreatedInCapture:
			x = gen.Start
		}
		out = append(out,
			mk("process_create", beginRef, string(launchTokHandleLaunchApp)+":begin", x, beginOf(app)),
			mk("app_ability_load", string(launchTokHandleLaunchApp)+":begin", string(launchTokHandleLaunchAbility)+":end", beginOf(app), endOf(ability)))
	} else {
		for _, id := range []string{"process_create", "app_ability_load"} {
			out = append(out, launchDerivedPhase{ID: id, Status: "belongs_to_first_launch_of_generation", Derived: true, Attribute: "first_launch_of_generation"})
		}
	}
	out = append(out,
		mk("business_init", string(launchTokHandleLaunchAbility)+":end", string(launchTokAbilityTransaction)+":end", endOf(ability), endOf(transaction)),
		mk("page_load", string(launchTokAbilityTransaction)+":end", string(launchTokReceiveVsyncWM)+":end", endOf(transaction), endOf(vsync)))
	refresh := mk("page_refresh", string(launchTokReceiveVsyncWM)+":end", "no_end_token", endOf(vsync), nil)
	out = append(out, refresh)
	return out
}

func (a *launchAssembly) assembleSystemAndDesktop(records, splash []*launchRecord) {
	type akey struct {
		gen               launchGenerationKey
		payload           int
		name, cookie, tok string
	}
	occurrence := map[akey]int{}
	for _, r := range records {
		var kind launchProtocol
		switch r.Token {
		case launchTokLaunching:
			kind = launchProtocolSystemLaunch
		case launchTokStartSceneFromIcon, launchTokLauncherFromIcon:
			kind = launchProtocolDesktopScene
		default:
			continue
		}
		k := akey{r.Generation, r.PayloadPID, r.Name, r.Cookie, string(r.Token)}
		occurrence[k]++
		inst := &launchInstance{Kind: kind, Generation: r.Generation, Ordinal: occurrence[k], PayloadPID: r.PayloadPID, Name: r.Name, Cookie: r.Cookie, Package: r.Package, Anchor: *r}
		inst.ID = launchAsyncInstanceID(kind, r, inst.Ordinal)
		a.addInstance(inst)
		if kind == launchProtocolSystemLaunch {
			a.launches = append(a.launches, inst)
		} else {
			a.scenes = append(a.scenes, inst)
		}
	}
	// Launch-side protocol records bind by emitter generation + byte-equal
	// package (+ exact completion ordinal), structurally unique.
	launchesByPkg := map[launchGenerationKey]map[string][]*launchInstance{}
	for _, inst := range a.launches {
		m := launchesByPkg[inst.Generation]
		if m == nil {
			m = map[string][]*launchInstance{}
			launchesByPkg[inst.Generation] = m
		}
		m[inst.Package] = append(m[inst.Package], inst)
	}
	uniqueLaunch := func(gen launchGenerationKey, pkg string) *launchInstance {
		// Every bound token carries a non-empty typed package argument.
		if l := launchesByPkg[gen][pkg]; len(l) == 1 {
			return l[0]
		}
		return nil
	}
	completions := map[*launchInstance][]*launchRecord{}
	cold := map[*launchInstance][]*launchRecord{}
	// notBindable: a launch whose package is not unique in its emitter
	// generation, for which a record of this token exists but could not be
	// bound to one launch (the record itself is unattributed, never dropped).
	notBindable := map[*launchInstance]map[launchTokenID]bool{}
	for _, r := range records {
		switch r.Token {
		case launchTokLaunchCompleted, launchTokStartProc, launchTokStartProcess, launchTokDispatchingStart, launchTokColdAppStart:
		default:
			continue
		}
		inst := uniqueLaunch(r.Generation, r.Package)
		if inst == nil {
			a.l.Unattributed = append(a.l.Unattributed, *r)
			for _, l := range launchesByPkg[r.Generation][r.Package] {
				if notBindable[l] == nil {
					notBindable[l] = map[launchTokenID]bool{}
				}
				notBindable[l][r.Token] = true
			}
			continue
		}
		inst.Observations = append(inst.Observations, *r)
		switch r.Token {
		case launchTokLaunchCompleted:
			completions[inst] = append(completions[inst], r)
		case launchTokColdAppStart:
			cold[inst] = append(cold[inst], r)
		}
	}
	boundActivity := map[*launchRecord]bool{}
	for _, inst := range a.launches {
		cs := completions[inst]
		types := map[string]bool{}
		numbers := map[int]bool{}
		for _, c := range cs {
			types[c.ReportedType] = true
			numbers[c.Number] = true
		}
		switch {
		case len(cs) == 0 && notBindable[inst][launchTokLaunchCompleted]:
			inst.ReportedTypeBasis = "completion_record_not_bindable_launch_not_unique"
		case len(cs) == 0:
			inst.ReportedTypeBasis = "no_completion_record"
		case len(types) == 1:
			inst.ReportedType, inst.ReportedTypeBasis = cs[0].ReportedType, "relayed_from_completion_record"
		default:
			inst.ReportedTypeBasis = "conflicting_completion_records_not_relayed"
		}
		if len(numbers) == 1 {
			for _, r := range records {
				if r.Token == launchTokLaunchingActivity && r.Generation == inst.Generation && numbers[r.Number] {
					inst.Observations = append(inst.Observations, *r)
					boundActivity[r] = true
				}
			}
		}
		switch c := cold[inst]; {
		case len(c) == 0 && notBindable[inst][launchTokColdAppStart]:
			inst.VendorColdAppStart = "not_bindable_launch_not_unique"
		case len(c) == 0:
			inst.VendorColdAppStart = "absent"
		case len(c) == 1:
			inst.VendorColdAppStart = c[0].Completion
		default:
			inst.VendorColdAppStart = "ambiguous_multiple_records"
		}
		if inst.Anchor.End != nil {
			// The completion instant is the witnessed async end, also when the
			// begin predates the capture (end_only / begin_before_capture).
			inst.Endpoints = append(inst.Endpoints, launchWitnessedAt(launchEndpointSystemLaunchComplete, "launching_async_end", &inst.Anchor, inst.Anchor.End))
		} else {
			inst.Endpoints = append(inst.Endpoints, launchNotWitnessed(launchEndpointSystemLaunchComplete, "launching_async_end_not_in_capture:"+launchPublicCompletion(inst.Anchor.Completion)))
		}
		sort.SliceStable(inst.Observations, func(i, j int) bool {
			return inst.Observations[i].firstPoint().Line < inst.Observations[j].firstPoint().Line
		})
	}
	// launchingActivity records bound to no launch (no unique completion
	// ordinal) are unattributed, never dropped.
	for _, r := range records {
		if r.Token == launchTokLaunchingActivity && !boundActivity[r] {
			a.l.Unattributed = append(a.l.Unattributed, *r)
		}
	}
	// Splash surface of another container process: first record with a
	// byte-equal package, bound only to a capture-unique launch of it.
	byPkg := map[string][]*launchInstance{}
	for _, inst := range a.launches {
		byPkg[inst.Package] = append(byPkg[inst.Package], inst)
	}
	seenSplash := map[*launchInstance]bool{}
	for _, r := range splash {
		if l := byPkg[r.Package]; len(l) == 1 && !seenSplash[l[0]] {
			seenSplash[l[0]] = true
			l[0].Observations = append(l[0].Observations, *r)
		} else {
			a.l.Unattributed = append(a.l.Unattributed, *r)
		}
	}
	// Desktop reports: the interaction-latency record names its scene by an
	// exact sceneId field; bound to the unique scene instance of that name in
	// the same emitter generation.
	for _, r := range records {
		if r.Token != launchTokInteractionLatency {
			continue
		}
		scene := launchSceneIDField(r.SourceText)
		var match []*launchInstance
		for _, s := range a.scenes {
			if s.Generation == r.Generation && scene != "" && semanticVocabOperationHead(s.Name) == scene {
				match = append(match, s)
			}
		}
		if len(match) == 1 {
			match[0].Observations = append(match[0].Observations, *r)
		} else {
			a.l.Unattributed = append(a.l.Unattributed, *r)
		}
	}
	for _, s := range a.scenes {
		s.Endpoints = append(s.Endpoints, launchNotWitnessed(launchEndpointInteractive, "desktop_scene_has_no_app_interactive_token"))
	}
}

// launchSceneIDField returns the exact value of the record's one
// "sceneId =<token>" field. Fields are the comma-separated parts of the
// INTERACTION_COMPLETED_LATENCY argument; the key must open its field (after
// the separator's spaces), the value must be one whole token, and a record
// with no or several sceneId fields names no scene.
func launchSceneIDField(text string) string {
	const key = "sceneId ="
	v, n := "", 0
	for _, field := range strings.Split(text, ",") {
		if field = strings.TrimLeft(field, " "); strings.HasPrefix(field, key) {
			v, n = field[len(key):], n+1
		}
	}
	if n != 1 || !launchWholeToken(v) {
		return ""
	}
	return v
}

// attributeRenderServiceReports: a first-frame report names an exact pid; it
// belongs to that pid's live generation at the report row. With none there
// it stays unattributed. Every report is listed on its instance with its
// order against that instance's anchor row; only one report per instance is
// ever witnessed (N5, R-391-5 Q7):
//   - exactly one native ability instance: the first report after its anchor
//     row is witnessed; a report before the anchor and every later report
//     are candidates;
//   - several instances: every report is a candidate on each (row order
//     never decides between launches of one generation).
func (a *launchAssembly) attributeRenderServiceReports(reports []*launchRecord) {
	witnessed := map[*launchInstance]bool{}
	for _, r := range reports {
		target := r.TargetGeneration
		line := r.firstPoint().Line
		alive := false
		if target != nil {
			if f := a.b.facts[launchTidGen{tid: target.HostTGID, ordinal: target.Ordinal}]; f != nil {
				alive = f.firstSeen.Line > 0 && f.firstSeen.Line <= line && (f.death == nil || f.death.Line >= line)
			}
		}
		var natives []*launchInstance
		if alive {
			natives = a.natives[*target]
		}
		switch len(natives) {
		case 0:
			a.l.Unattributed = append(a.l.Unattributed, *r)
		case 1:
			n := natives[0]
			ep := launchWitnessedAt(launchEndpointSystemFirstFrame, "exact_reported_pid_live_generation_single_instance", r, r.Begin)
			switch {
			case line < n.Anchor.firstPoint().Line:
				ep.Status, ep.Basis, ep.Order = launchStatusCandidate, "exact_reported_pid_live_generation_report_precedes_launch_anchor", launchOrderBeforeAnchor
			case witnessed[n]:
				ep.Status, ep.Basis, ep.Order = launchStatusCandidate, "exact_reported_pid_live_generation_later_report", launchOrderAfterFirstReport
			default:
				ep.Order = launchOrderFirstAfterAnchor
				witnessed[n] = true
			}
			n.Endpoints = append(n.Endpoints, ep)
		default:
			for _, n := range natives {
				ep := launchWitnessedAt(launchEndpointSystemFirstFrame, "exact_reported_pid_live_generation_multiple_instances", r, r.Begin)
				ep.Status, ep.Order = launchStatusCandidate, launchOrderAfterAnchor
				if line < n.Anchor.firstPoint().Line {
					ep.Order = launchOrderBeforeAnchor
				}
				n.Endpoints = append(n.Endpoints, ep)
			}
		}
	}
	for _, list := range a.natives {
		for _, n := range list {
			has := false
			for _, ep := range n.Endpoints {
				if ep.Kind == launchEndpointSystemFirstFrame {
					has = true
				}
			}
			if !has {
				n.Endpoints = append(n.Endpoints, launchNotWitnessed(launchEndpointSystemFirstFrame, "no_first_frame_report_for_generation"))
			}
			n.Endpoints = append(n.Endpoints,
				launchNotWitnessed(launchEndpointDisplayPresented, launchBasisNoPresentationRecord),
				launchNotWitnessed(launchEndpointInteractive, "no_interactive_token_for_protocol"))
		}
	}
}

// relateSelfReportedPackages: a system launch of package P and the unique
// generation whose leader self-reports a surface of P with a class
// byte-equal to one of its activities' performCreate classes.
func (a *launchAssembly) relateSelfReportedPackages() {
	for _, inst := range a.launches {
		var owners []launchGenerationKey
		for key, surfaces := range a.selfSurfaces {
			classes := map[string]bool{}
			for _, act := range a.activities[key] {
				if act.Class != "" {
					classes[act.Class] = true
				}
			}
			for _, s := range surfaces {
				if s.Package == inst.Package && classes[s.Class] {
					owners = append(owners, key)
					break
				}
			}
		}
		if len(owners) != 1 {
			if len(owners) > 1 {
				a.l.Caveats = append(a.l.Caveats, fmt.Sprintf("launch_self_report_ambiguous=true; package=%s generations=%d; no self-reported relation was published", inst.Package, len(owners)))
			}
			continue
		}
		owner := owners[0]
		to := "generation:" + owner.String()
		if procs := a.processes[owner]; len(procs) == 1 {
			to = procs[0].ID
		}
		a.l.Relations = append(a.l.Relations, launchRelation{Basis: launchRelationSelfReported, From: inst.ID, To: to, Exact: true})
		g := a.generation(owner)
		// A created_in_capture generation always has its creation row.
		if g.StartKind == launchStartCreatedInCapture && inst.Anchor.Begin != nil {
			offset := (g.Start.Ts - inst.Anchor.Begin.Ts) * 1000
			inst.ProcessCreationOffsetMs = &offset
		}
	}
}

// relateDesktopToLaunch: desktop scene and system launch whose package tokens
// are byte-equal and each capture-unique.
func (a *launchAssembly) relateDesktopToLaunch() {
	scenes := map[string][]*launchInstance{}
	for _, s := range a.scenes {
		// Only startSceneFromIcon scenes carry a package argument.
		if s.Package != "" {
			scenes[s.Package] = append(scenes[s.Package], s)
		}
	}
	launches := map[string][]*launchInstance{}
	for _, l := range a.launches {
		launches[l.Package] = append(launches[l.Package], l)
	}
	for pkg, ls := range launches {
		if len(ls) == 1 && len(scenes[pkg]) == 1 {
			a.l.Relations = append(a.l.Relations, launchRelation{Basis: launchRelationExactPackage, From: scenes[pkg][0].ID, To: ls[0].ID, Exact: true})
		}
	}
}

// relateShellTimeOverlap: native ability instances and system launches whose
// witnessed extents intersect. This is time only, never identity.
func (a *launchAssembly) relateShellTimeOverlap() {
	for _, list := range a.natives {
		for _, n := range list {
			nb, ne, ok := launchInstanceExtent(n, a.l.CaptureLast)
			if !ok {
				continue
			}
			for _, l := range a.launches {
				lb, le, ok := launchInstanceExtent(l, a.l.CaptureLast)
				if !ok || ne < lb || le < nb {
					continue
				}
				a.l.Relations = append(a.l.Relations, launchRelation{Basis: launchRelationTimeOverlap, From: n.ID, To: l.ID, Exact: false, Note: "time intervals intersect; not proven to be the same launch"})
			}
		}
	}
}

// launchInstanceExtent is the witnessed extent of an instance: its anchor
// begin to the latest of its anchor end and its own witnessed endpoints; an
// anchor open at capture end extends to the capture's last row.
func launchInstanceExtent(inst *launchInstance, captureLast launchPoint) (float64, float64, bool) {
	if inst.Anchor.Begin == nil {
		return 0, 0, false
	}
	begin, end := inst.Anchor.Begin.Ts, inst.Anchor.Begin.Ts
	switch {
	case inst.Anchor.End != nil:
		end = inst.Anchor.End.Ts
	case inst.Anchor.Completion == launchCompletionOpenAtCaptureEnd:
		end = captureLast.Ts
	}
	for _, ep := range inst.Endpoints {
		if ep.Status == launchStatusWitnessed && ep.At != nil && ep.At.Ts > end {
			end = ep.At.Ts
		}
	}
	return begin, end, true
}

func (a *launchAssembly) publish() {
	sort.SliceStable(a.insts, func(i, j int) bool {
		li, lj := a.insts[i].Anchor.firstPoint().Line, a.insts[j].Anchor.firstPoint().Line
		if li != lj {
			return li < lj
		}
		return a.insts[i].ID < a.insts[j].ID
	})
	for _, inst := range a.insts {
		sort.SliceStable(inst.Phases, func(i, j int) bool { return inst.Phases[i].firstPoint().Line < inst.Phases[j].firstPoint().Line })
		a.l.Instances = append(a.l.Instances, *inst)
	}
	keys := make([]launchGenerationKey, 0, len(a.gens))
	for k := range a.gens {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].HostTGID != keys[j].HostTGID {
			return keys[i].HostTGID < keys[j].HostTGID
		}
		return keys[i].Ordinal < keys[j].Ordinal
	})
	for _, k := range keys {
		a.l.Generations = append(a.l.Generations, *a.gens[k])
	}
	sort.SliceStable(a.l.Relations, func(i, j int) bool {
		if a.l.Relations[i].From != a.l.Relations[j].From {
			return a.l.Relations[i].From < a.l.Relations[j].From
		}
		return a.l.Relations[i].To < a.l.Relations[j].To
	})
	sort.SliceStable(a.l.Unattributed, func(i, j int) bool {
		return a.l.Unattributed[i].firstPoint().Line < a.l.Unattributed[j].firstPoint().Line
	})
}
