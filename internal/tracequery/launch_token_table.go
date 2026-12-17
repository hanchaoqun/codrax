package tracequery

import (
	"strconv"
	"strings"
)

// launch_token_table.go — HMC-04.3 slice 3: the versioned launch source
// protocol token table (design §5.2).
//
// One row per token; there is no per-token code path. A token matches only a
// captured trace-mark record name (never question or answer text), only on
// the operation head (one "H:" marker and one "[hex,hex,hex]#" chain prefix
// stripped by semanticVocabOperationHead), and only by exact byte equality:
//
//   - exact: the whole head equals Text;
//   - fixed_prefix: the head starts with Text and the remainder is the typed
//     argument (a package, a class, a frame number, a pid), validated by the
//     row's argument kind;
//   - qualified_function: a hitrace C++ signature head; the qualified
//     function name (return type and "virtual" dropped, up to the parameter
//     list) equals Text, and the text after the parameter list ("##<bundle>")
//     is kept as a typed attachment.
//
// Unknown names are never inferred. Every row declares its role, scope and
// whether it may mint an instance. Rows whose token has no hit in the
// 75-capture Donghu corpus are marked so and are pinned by synthetic cases.

const launchTokenTableVersion = "launch_tokens/v1"

type launchProtocol string

const (
	launchProtocolNativeAbility   launchProtocol = "native_ability"
	launchProtocolNativeExtension launchProtocol = "native_extension"
	launchProtocolContainerApp    launchProtocol = "container_activity"
	// launchProtocolContainerProcess is the instance kind minted by the
	// container activity protocol's process anchor (ActivityThreadMain).
	launchProtocolContainerProcess launchProtocol = "container_process"
	launchProtocolSystemLaunch     launchProtocol = "container_system_launch"
	launchProtocolDesktopScene     launchProtocol = "desktop_scene"
	launchProtocolRenderService    launchProtocol = "render_service_report"
	launchProtocolAppInteractive   launchProtocol = "app_interactive"
)

type launchTokenRole string

const (
	launchRoleBoundaryAnchor launchTokenRole = "boundary_anchor"
	launchRoleObservedPhase  launchTokenRole = "observed_phase"
	launchRoleEvent          launchTokenRole = "event"
	launchRoleEndpoint       launchTokenRole = "endpoint"
	launchRoleSystemRecord   launchTokenRole = "system_protocol_record"
)

type launchTokenScope string

const (
	// launchScopeLeader: only the process generation leader (row tid == row
	// TGID) emits the token.
	launchScopeLeader launchTokenScope = "leader"
	// launchScopeProcess: any thread of the host process (membership by host
	// TGID, never by name).
	launchScopeProcess launchTokenScope = "process"
	// launchScopeSystemProcess: another process emits a protocol record that
	// names its subject by an exact machine token (package, pid).
	launchScopeSystemProcess launchTokenScope = "system_process"
)

type launchTokenMatch string

const (
	launchMatchExact             launchTokenMatch = "exact"
	launchMatchFixedPrefix       launchTokenMatch = "fixed_prefix"
	launchMatchQualifiedFunction launchTokenMatch = "qualified_function"
)

// launchTokenArg is the typed argument kind of a fixed-prefix token.
type launchTokenArg string

const (
	launchArgNone launchTokenArg = ""
	// launchArgPackage: a whole machine package token (no spaces, no '/').
	launchArgPackage launchTokenArg = "package"
	// launchArgClass: a whole class token (no spaces).
	launchArgClass launchTokenArg = "class"
	// launchArgPackageClass: "<package>/<class>", both whole tokens.
	launchArgPackageClass launchTokenArg = "package_class"
	// launchArgDigits: a decimal frame or sequence number.
	launchArgDigits launchTokenArg = "digits"
	// launchArgPID: a positive decimal process id.
	launchArgPID launchTokenArg = "pid"
	// launchArgLeaderWindow: "WM_<pid>" followed by a space or the end; the
	// pid must equal the emitting row's host TGID (checked at match time).
	launchArgLeaderWindow launchTokenArg = "leader_window"
	// launchArgCompletion: "<N>:completed-<type>:<package>".
	launchArgCompletion launchTokenArg = "completion"
	// launchArgText: source-reported text kept verbatim as an attachment.
	launchArgText launchTokenArg = "text"
)

type launchTokenID string

// launchTokenAttachment types the text after a qualified function's
// parameter list ("##<value>"): its meaning is per function and declared by
// the row, never guessed.
type launchTokenAttachment string

const (
	launchAttachNone        launchTokenAttachment = ""
	launchAttachBundle      launchTokenAttachment = "bundle"
	launchAttachAbilityName launchTokenAttachment = "ability_name"
)

type launchToken struct {
	ID       launchTokenID
	Protocol launchProtocol
	// Actions lists the trace-mark actions the token is read on ("B", "S",
	// "F", "I"); S and F always come together for an async token.
	Actions string
	Match   launchTokenMatch
	Text    string
	Arg     launchTokenArg
	Role    launchTokenRole
	Scope   launchTokenScope
	Mints   bool
	// Attachment declares the meaning of a qualified function's "##" text.
	Attachment launchTokenAttachment
	// ZeroCorpusHits marks a protocol form absent from the 75-capture
	// corpus; it is pinned by a synthetic case.
	ZeroCorpusHits bool
}

const (
	launchTokSpawnClearEnv        launchTokenID = "native.appspawn_clear_env_hook"
	launchTokSpawnSpawning        launchTokenID = "native.appspawn_spawning_hook"
	launchTokSpawnPreReply        launchTokenID = "native.appspawn_pre_reply_hook"
	launchTokSpawnPostReply       launchTokenID = "native.appspawn_post_reply_hook"
	launchTokMainThreadAttach     launchTokenID = "native.main_thread_attach"
	launchTokHandleLaunchApp      launchTokenID = "native.handle_launch_application"
	launchTokHandleLaunchAbility  launchTokenID = "native.handle_launch_ability"
	launchTokAbilityTransaction   launchTokenID = "native.handle_ability_transaction"
	launchTokJsOnStart            launchTokenID = "native.js_ui_ability_on_start"
	launchTokJsOnForeground       launchTokenID = "native.js_ui_ability_on_foreground"
	launchTokImplForeground       launchTokenID = "native.ui_ability_impl_foreground"
	launchTokCallOnCreate         launchTokenID = "native.call_object_method_on_create"
	launchTokRunPage              launchTokenID = "native.page_router_run_page"
	launchTokLoadPandaFile        launchTokenID = "native.load_js_panda_file_secure"
	launchTokModuleInstantiate    launchTokenID = "native.source_text_module_instantiate"
	launchTokModuleEvaluate       launchTokenID = "native.source_text_module_evaluate"
	launchTokReceiveVsyncWM       launchTokenID = "native.receive_vsync_leader_window"
	launchTokExtensionTransaction launchTokenID = "native.handle_extension_transaction"

	launchTokPostFork           launchTokenID = "container.post_fork"
	launchTokPostZygoteFork     launchTokenID = "container.post_zygote_fork"
	launchTokZygoteInit         launchTokenID = "container.zygote_init"
	launchTokActivityThreadMain launchTokenID = "container.activity_thread_main"
	launchTokBindApplication    launchTokenID = "container.bind_application"
	launchTokMakeApplication    launchTokenID = "container.make_application"
	launchTokActivityStart      launchTokenID = "container.activity_start"
	launchTokPerformCreate      launchTokenID = "container.perform_create"
	launchTokActivityResume     launchTokenID = "container.activity_resume"
	launchTokActivityPause      launchTokenID = "container.activity_pause"
	launchTokActivityStop       launchTokenID = "container.activity_stop"
	launchTokActivityDestroy    launchTokenID = "container.activity_destroy"
	launchTokDoFrame            launchTokenID = "container.choreographer_do_frame"
	launchTokSplashSurface      launchTokenID = "container.splash_screen_surface"
	launchTokSelfSurface        launchTokenID = "container.self_reported_surface"

	launchTokLaunching          launchTokenID = "system.launching"
	launchTokLaunchingActivity  launchTokenID = "system.launching_activity"
	launchTokLaunchCompleted    launchTokenID = "system.launching_activity_completed"
	launchTokStartProc          launchTokenID = "system.start_proc"
	launchTokStartProcess       launchTokenID = "system.start_process"
	launchTokDispatchingStart   launchTokenID = "system.dispatching_start_process"
	launchTokColdAppStart       launchTokenID = "system.vendor_cold_app_start"
	launchTokStartSceneFromIcon launchTokenID = "desktop.start_scene_from_icon"
	launchTokLauncherFromIcon   launchTokenID = "desktop.launcher_app_launch_from_icon"
	launchTokInteractionLatency launchTokenID = "desktop.interaction_completed_latency"
	launchTokRSFirstFrame       launchTokenID = "render_service.report_event_first_frame"
	launchTokReportFullyDrawn   launchTokenID = "app.report_fully_drawn"
)

// launchTokenTableV1 is the whole adapter v1. Order matters only where one
// fixed prefix extends another (the longer, more specific row first).
var launchTokenTableV1 = []launchToken{
	// Native ability protocol.
	{ID: launchTokSpawnClearEnv, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchExact, Text: "AppSpawnExecuteClearEnvHook", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokSpawnSpawning, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchExact, Text: "AppSpawnExecuteSpawningHook", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokSpawnPreReply, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchExact, Text: "AppSpawnExecutePreReplyHook", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokSpawnPostReply, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchExact, Text: "AppSpawnExecutePostReplyHook", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokMainThreadAttach, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchQualifiedFunction, Text: "OHOS::AppExecFwk::MainThread::Attach", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokHandleLaunchApp, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchQualifiedFunction, Text: "OHOS::AppExecFwk::MainThread::HandleLaunchApplication", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokHandleLaunchAbility, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchQualifiedFunction, Text: "OHOS::AppExecFwk::MainThread::HandleLaunchAbility", Role: launchRoleBoundaryAnchor, Scope: launchScopeLeader, Mints: true, Attachment: launchAttachBundle},
	{ID: launchTokAbilityTransaction, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchQualifiedFunction, Text: "OHOS::AbilityRuntime::UIAbilityThread::HandleAbilityTransaction", Role: launchRoleObservedPhase, Scope: launchScopeLeader, Attachment: launchAttachAbilityName},
	{ID: launchTokJsOnStart, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchQualifiedFunction, Text: "OHOS::AbilityRuntime::JsUIAbility::OnStart", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokJsOnForeground, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchQualifiedFunction, Text: "OHOS::AbilityRuntime::JsUIAbility::OnForeground", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokImplForeground, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchQualifiedFunction, Text: "OHOS::AbilityRuntime::UIAbilityImpl::Foreground", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokCallOnCreate, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchExact, Text: "CallObjectMethod:onCreate", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokRunPage, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchExact, Text: "PageRouterManager::RunPage", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokLoadPandaFile, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchFixedPrefix, Text: "JSPandaFileManager::LoadJSPandaFileSecure:", Arg: launchArgText, Role: launchRoleEvent, Scope: launchScopeProcess},
	{ID: launchTokModuleInstantiate, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchExact, Text: "SourceTextModule::Instantiate", Role: launchRoleEvent, Scope: launchScopeProcess},
	{ID: launchTokModuleEvaluate, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchFixedPrefix, Text: "SourceTextModule::Evaluate, entryPoint:", Arg: launchArgText, Role: launchRoleEvent, Scope: launchScopeProcess},
	{ID: launchTokReceiveVsyncWM, Protocol: launchProtocolNativeAbility, Actions: "B", Match: launchMatchFixedPrefix, Text: "ReceiveVsync name:", Arg: launchArgLeaderWindow, Role: launchRoleEndpoint, Scope: launchScopeLeader},
	{ID: launchTokExtensionTransaction, Protocol: launchProtocolNativeExtension, Actions: "B", Match: launchMatchQualifiedFunction, Text: "OHOS::AbilityRuntime::ExtensionAbilityThread::HandleExtensionTransaction", Role: launchRoleBoundaryAnchor, Scope: launchScopeLeader, Mints: true},

	// Container activity protocol.
	{ID: launchTokPostFork, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchExact, Text: "PostFork", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokPostZygoteFork, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchExact, Text: "PostZygoteFork", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokZygoteInit, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchExact, Text: "ZygoteInit", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokActivityThreadMain, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchExact, Text: "ActivityThreadMain", Role: launchRoleBoundaryAnchor, Scope: launchScopeLeader, Mints: true},
	{ID: launchTokBindApplication, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchExact, Text: "bindApplication", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokMakeApplication, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchExact, Text: "makeApplication", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokActivityStart, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchExact, Text: "activityStart", Role: launchRoleBoundaryAnchor, Scope: launchScopeLeader, Mints: true},
	{ID: launchTokPerformCreate, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchFixedPrefix, Text: "performCreate:", Arg: launchArgClass, Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokActivityResume, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchExact, Text: "activityResume", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokActivityPause, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchExact, Text: "activityPause", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokActivityStop, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchExact, Text: "activityStop", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokActivityDestroy, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchExact, Text: "activityDestroy", Role: launchRoleObservedPhase, Scope: launchScopeLeader},
	{ID: launchTokDoFrame, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchFixedPrefix, Text: "Choreographer#doFrame ", Arg: launchArgDigits, Role: launchRoleEndpoint, Scope: launchScopeLeader},
	{ID: launchTokSplashSurface, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchFixedPrefix, Text: "DrawFrames setSurfaceName Splash Screen ", Arg: launchArgPackage, Role: launchRoleEvent, Scope: launchScopeSystemProcess},
	{ID: launchTokSelfSurface, Protocol: launchProtocolContainerApp, Actions: "B", Match: launchMatchFixedPrefix, Text: "DrawFrames setSurfaceName ", Arg: launchArgPackageClass, Role: launchRoleEndpoint, Scope: launchScopeLeader},

	// Container system launch protocol (emitted by the system process; the
	// emitter is identified by host TGID and generation, never by name).
	{ID: launchTokLaunching, Protocol: launchProtocolSystemLaunch, Actions: "SF", Match: launchMatchFixedPrefix, Text: "launching: ", Arg: launchArgPackage, Role: launchRoleBoundaryAnchor, Scope: launchScopeSystemProcess, Mints: true},
	{ID: launchTokLaunchCompleted, Protocol: launchProtocolSystemLaunch, Actions: "I", Match: launchMatchFixedPrefix, Text: "launchingActivity#", Arg: launchArgCompletion, Role: launchRoleSystemRecord, Scope: launchScopeSystemProcess},
	{ID: launchTokLaunchingActivity, Protocol: launchProtocolSystemLaunch, Actions: "SF", Match: launchMatchFixedPrefix, Text: "launchingActivity#", Arg: launchArgDigits, Role: launchRoleSystemRecord, Scope: launchScopeSystemProcess},
	{ID: launchTokStartProc, Protocol: launchProtocolSystemLaunch, Actions: "B", Match: launchMatchFixedPrefix, Text: "Start proc: ", Arg: launchArgPackage, Role: launchRoleSystemRecord, Scope: launchScopeSystemProcess},
	{ID: launchTokStartProcess, Protocol: launchProtocolSystemLaunch, Actions: "B", Match: launchMatchFixedPrefix, Text: "startProcess:", Arg: launchArgPackage, Role: launchRoleSystemRecord, Scope: launchScopeSystemProcess},
	{ID: launchTokDispatchingStart, Protocol: launchProtocolSystemLaunch, Actions: "B", Match: launchMatchFixedPrefix, Text: "dispatchingStartProcess:", Arg: launchArgPackage, Role: launchRoleSystemRecord, Scope: launchScopeSystemProcess},
	{ID: launchTokColdAppStart, Protocol: launchProtocolSystemLaunch, Actions: "SF", Match: launchMatchFixedPrefix, Text: "ColdAppStart:", Arg: launchArgPackage, Role: launchRoleSystemRecord, Scope: launchScopeSystemProcess},

	// Desktop scene protocol.
	{ID: launchTokStartSceneFromIcon, Protocol: launchProtocolDesktopScene, Actions: "SF", Match: launchMatchFixedPrefix, Text: "[Window]startSceneFromIcon bundleName:", Arg: launchArgPackage, Role: launchRoleBoundaryAnchor, Scope: launchScopeSystemProcess, Mints: true},
	{ID: launchTokLauncherFromIcon, Protocol: launchProtocolDesktopScene, Actions: "SF", Match: launchMatchExact, Text: "LAUNCHER_APP_LAUNCH_FROM_ICON", Role: launchRoleBoundaryAnchor, Scope: launchScopeSystemProcess, Mints: true},
	{ID: launchTokInteractionLatency, Protocol: launchProtocolDesktopScene, Actions: "B", Match: launchMatchFixedPrefix, Text: "INTERACTION_COMPLETED_LATENCY: ", Arg: launchArgText, Role: launchRoleSystemRecord, Scope: launchScopeSystemProcess},

	// Render service report: never mints, only an endpoint attributed by the
	// exact reported pid.
	{ID: launchTokRSFirstFrame, Protocol: launchProtocolRenderService, Actions: "B", Match: launchMatchFixedPrefix, Text: "RSJankStats::ReportEventFirstFrame app pid ", Arg: launchArgPID, Role: launchRoleEndpoint, Scope: launchScopeSystemProcess},

	// Application-side interactive witness (Android Activity.reportFullyDrawn
	// trace section). Attributed to an activity by the leader's own record
	// sequence, so leader scope; a worker-thread call is not attributed.
	// Absent from the corpus (C-18).
	{ID: launchTokReportFullyDrawn, Protocol: launchProtocolAppInteractive, Actions: "B", Match: launchMatchFixedPrefix, Text: "reportFullyDrawn() for ", Arg: launchArgText, Role: launchRoleEndpoint, Scope: launchScopeLeader, ZeroCorpusHits: true},
}

// launchTokenMatchResult is one record's typed match.
type launchTokenMatchResult struct {
	Token *launchToken
	// Arg is the typed argument (package, class, digits, pid text, or the
	// verbatim source text for launchArgText).
	Arg string
	// Package / Class split launchArgPackageClass and launchArgCompletion.
	Package string
	Class   string
	// Number carries a digits/pid/completion ordinal argument.
	Number int
	// ReportedType is the completion record's source label (cold/warm/hot).
	ReportedType string
	// Attachment is the text after a qualified function's parameter list
	// (e.g. "##<bundle>"), kept typed and never matched.
	Attachment  string
	Bundle      string
	AbilityName string
}

var launchTokenIndex = buildLaunchTokenIndex(launchTokenTableV1)

type launchTokenIndexes struct {
	exact     map[string][]*launchToken
	qualified map[string][]*launchToken
	prefix    []*launchToken
}

func buildLaunchTokenIndex(table []launchToken) launchTokenIndexes {
	ix := launchTokenIndexes{exact: map[string][]*launchToken{}, qualified: map[string][]*launchToken{}}
	for i := range table {
		tok := &table[i]
		switch tok.Match {
		case launchMatchExact:
			ix.exact[tok.Text] = append(ix.exact[tok.Text], tok)
		case launchMatchQualifiedFunction:
			ix.qualified[tok.Text] = append(ix.qualified[tok.Text], tok)
		case launchMatchFixedPrefix:
			ix.prefix = append(ix.prefix, tok)
		}
	}
	return ix
}

func launchTokenActionAllowed(tok *launchToken, action string) bool {
	return len(action) == 1 && strings.Contains(tok.Actions, action)
}

// matchLaunchToken matches one parsed trace-mark record against table v1.
// rowTGID is the emitting row's host TGID (for the leader-window argument).
func matchLaunchToken(action, name string, rowTGID int) (launchTokenMatchResult, bool) {
	head := semanticVocabOperationHead(name)
	for _, tok := range launchTokenIndex.exact[head] {
		if launchTokenActionAllowed(tok, action) {
			return launchTokenMatchResult{Token: tok}, true
		}
	}
	if fn, attachment, ok := launchQualifiedFunctionName(head); ok {
		for _, tok := range launchTokenIndex.qualified[fn] {
			if launchTokenActionAllowed(tok, action) {
				res := launchTokenMatchResult{Token: tok, Attachment: attachment}
				if value, ok := strings.CutPrefix(attachment, "##"); ok && launchWholeToken(value) {
					switch tok.Attachment {
					case launchAttachBundle:
						res.Bundle = value
					case launchAttachAbilityName:
						res.AbilityName = value
					}
				}
				return res, true
			}
		}
	}
	for _, tok := range launchTokenIndex.prefix {
		if !launchTokenActionAllowed(tok, action) || !strings.HasPrefix(head, tok.Text) {
			continue
		}
		if res, ok := launchTokenTypedArgument(tok, head[len(tok.Text):], rowTGID); ok {
			return res, true
		}
	}
	return launchTokenMatchResult{}, false
}

// launchWholeToken reports a non-empty machine token without whitespace.
func launchWholeToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\n', '\r':
			return false
		}
	}
	return true
}

func launchDigits(s string) (int, bool) {
	if s == "" || len(s) > 9 {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

func launchTokenTypedArgument(tok *launchToken, rest string, rowTGID int) (launchTokenMatchResult, bool) {
	res := launchTokenMatchResult{Token: tok, Arg: rest}
	switch tok.Arg {
	case launchArgPackage:
		if !launchWholeToken(rest) || strings.Contains(rest, "/") {
			return res, false
		}
		res.Package = rest
	case launchArgClass:
		if !launchWholeToken(rest) {
			return res, false
		}
		res.Class = rest
	case launchArgPackageClass:
		i := strings.IndexByte(rest, '/')
		if i <= 0 || i == len(rest)-1 || !launchWholeToken(rest) || strings.Count(rest, "/") != 1 {
			return res, false
		}
		res.Package, res.Class = rest[:i], rest[i+1:]
	case launchArgDigits:
		n, ok := launchDigits(rest)
		if !ok {
			return res, false
		}
		res.Number = n
	case launchArgPID:
		n, ok := launchDigits(rest)
		if !ok || n <= 0 {
			return res, false
		}
		res.Number = n
	case launchArgLeaderWindow:
		if !strings.HasPrefix(rest, "WM_") {
			return res, false
		}
		digits := rest[3:]
		if i := strings.IndexByte(digits, ' '); i >= 0 {
			digits = digits[:i]
		}
		n, ok := launchDigits(digits)
		if !ok || n <= 0 || n != rowTGID {
			return res, false
		}
		res.Number = n
	case launchArgCompletion:
		// "<N>:completed-<type>:<package>"
		i := strings.IndexByte(rest, ':')
		if i <= 0 {
			return res, false
		}
		n, ok := launchDigits(rest[:i])
		if !ok {
			return res, false
		}
		tail := rest[i+1:]
		if !strings.HasPrefix(tail, "completed-") {
			return res, false
		}
		tail = tail[len("completed-"):]
		j := strings.IndexByte(tail, ':')
		if j <= 0 || !launchWholeToken(tail[:j]) || !launchWholeToken(tail[j+1:]) || strings.Contains(tail[j+1:], "/") {
			return res, false
		}
		res.Number, res.ReportedType, res.Package = n, tail[:j], tail[j+1:]
	case launchArgText:
		if rest == "" {
			return res, false
		}
	}
	return res, true
}

// launchQualifiedFunctionName parses a hitrace C++ signature head
// "[virtual] <return type> <qualified name>(<params>)<attachment>" into the
// qualified function name and the attachment after the balanced parameter
// list. Heads without a parameter list are not signatures. An empty name
// is returned as is: no table row has an empty text.
func launchQualifiedFunctionName(head string) (string, string, bool) {
	open := strings.IndexByte(head, '(')
	if open < 0 {
		return "", "", false
	}
	depth, closeAt := 0, -1
	for i := open; i < len(head); i++ {
		switch head[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				closeAt = i
			}
		}
		if closeAt >= 0 {
			break
		}
	}
	if closeAt < 0 {
		return "", "", false
	}
	prefix := strings.TrimRight(head[:open], " ")
	if i := strings.LastIndexByte(prefix, ' '); i >= 0 {
		prefix = prefix[i+1:]
	}
	return prefix, head[closeAt+1:], true
}
