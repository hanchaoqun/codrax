package tracequery

import (
	"fmt"
	"testing"
)

// HMC-04.3 slice 3: the versioned token table matches captured record names
// by exact bytes only. Every row is pinned by one synthetic record (rows with
// zero corpus hits included); near misses never match.
func TestHMC043LaunchTokenTableV1EveryRowExact(t *testing.T) {
	sample := map[launchTokenID]struct {
		action, name string
		tgid         int
	}{
		launchTokSpawnClearEnv:        {"B", "H:AppSpawnExecuteClearEnvHook", 1},
		launchTokSpawnSpawning:        {"B", "H:AppSpawnExecuteSpawningHook", 1},
		launchTokSpawnPreReply:        {"B", "H:AppSpawnExecutePreReplyHook", 1},
		launchTokSpawnPostReply:       {"B", "H:AppSpawnExecutePostReplyHook", 1},
		launchTokMainThreadAttach:     {"B", "H:void OHOS::AppExecFwk::MainThread::Attach(bool)", 1},
		launchTokHandleLaunchApp:      {"B", "H:" + launchFxHLApp[2:], 1},
		launchTokHandleLaunchAbility:  {"B", fmt.Sprintf(launchFxHLA, "com.x"), 1},
		launchTokAbilityTransaction:   {"B", launchFxHAT, 1},
		launchTokJsOnStart:            {"B", "H:virtual void OHOS::AbilityRuntime::JsUIAbility::OnStart(const Want &, sptr<AAFwk::SessionInfo>)", 1},
		launchTokJsOnForeground:       {"B", "H:virtual void OHOS::AbilityRuntime::JsUIAbility::OnForeground(const Want &)", 1},
		launchTokImplForeground:       {"B", "H:void OHOS::AbilityRuntime::UIAbilityImpl::Foreground(const AAFwk::Want &)", 1},
		launchTokCallOnCreate:         {"B", "H:CallObjectMethod:onCreate", 1},
		launchTokRunPage:              {"B", "H:PageRouterManager::RunPage", 1},
		launchTokLoadPandaFile:        {"B", "H:JSPandaFileManager::LoadJSPandaFileSecure:/data/x.abc", 1},
		launchTokModuleInstantiate:    {"B", "H:SourceTextModule::Instantiate", 1},
		launchTokModuleEvaluate:       {"B", "H:SourceTextModule::Evaluate, entryPoint:entry/ets/x", 1},
		launchTokReceiveVsyncWM:       {"B", fmt.Sprintf(launchFxVsync, 77), 77},
		launchTokExtensionTransaction: {"B", "H:void OHOS::AbilityRuntime::ExtensionAbilityThread::HandleExtensionTransaction(const Want &)", 1},
		launchTokPostFork:             {"B", "PostFork", 1},
		launchTokPostZygoteFork:       {"B", "PostZygoteFork", 1},
		launchTokZygoteInit:           {"B", "ZygoteInit", 1},
		launchTokActivityThreadMain:   {"B", "ActivityThreadMain", 1},
		launchTokBindApplication:      {"B", "bindApplication", 1},
		launchTokMakeApplication:      {"B", "makeApplication", 1},
		launchTokActivityStart:        {"B", "activityStart", 1},
		launchTokPerformCreate:        {"B", "performCreate:com.x.Main", 1},
		launchTokActivityResume:       {"B", "activityResume", 1},
		launchTokActivityPause:        {"B", "activityPause", 1},
		launchTokActivityStop:         {"B", "activityStop", 1},
		launchTokActivityDestroy:      {"B", "activityDestroy", 1},
		launchTokDoFrame:              {"B", "Choreographer#doFrame 12", 1},
		launchTokSplashSurface:        {"B", "DrawFrames setSurfaceName Splash Screen com.x", 1},
		launchTokSelfSurface:          {"B", "DrawFrames setSurfaceName com.x/com.x.Main", 1},
		launchTokLaunching:            {"S", "launching: com.x", 1},
		launchTokLaunchingActivity:    {"S", "launchingActivity#3", 1},
		launchTokLaunchCompleted:      {"I", "launchingActivity#3:completed-warm:com.x", 1},
		launchTokStartProc:            {"B", "Start proc: com.x", 1},
		launchTokStartProcess:         {"B", "startProcess:com.x", 1},
		launchTokDispatchingStart:     {"B", "dispatchingStartProcess:com.x", 1},
		launchTokColdAppStart:         {"F", "ColdAppStart:com.x", 1},
		launchTokStartSceneFromIcon:   {"S", "H:[Window]startSceneFromIcon bundleName:com.x", 1},
		launchTokLauncherFromIcon:     {"F", "H:LAUNCHER_APP_LAUNCH_FROM_ICON", 1},
		launchTokInteractionLatency:   {"B", "H:INTERACTION_COMPLETED_LATENCY: sceneId =X, e2eLatency=1(ms)", 1},
		launchTokRSFirstFrame:         {"B", fmt.Sprintf(launchFxRS, 77), 1},
		launchTokReportFullyDrawn:     {"B", "reportFullyDrawn() for com.x", 1},
	}
	if len(sample) != len(launchTokenTableV1) {
		t.Fatalf("samples=%d rows=%d", len(sample), len(launchTokenTableV1))
	}
	for _, row := range launchTokenTableV1 {
		s, ok := sample[row.ID]
		if !ok {
			t.Fatalf("row %s has no sample", row.ID)
		}
		m, ok := matchLaunchToken(s.action, s.name, s.tgid)
		if !ok || m.Token.ID != row.ID {
			t.Fatalf("row %s: sample %q matched %v %+v", row.ID, s.name, ok, m.Token)
		}
		// A chain prefix is stripped like the engine's operation head.
		if m2, ok := matchLaunchToken(s.action, "H:[1a,2b,3c]#"+semanticVocabOperationHead(s.name), s.tgid); !ok || m2.Token.ID != row.ID {
			t.Fatalf("row %s: chain-prefixed sample did not match", row.ID)
		}
		// Negative: a wrong action never matches the row.
		for _, action := range []string{"B", "E", "S", "F", "I", "C"} {
			if launchTokenActionAllowed(&row, action) {
				continue
			}
			if m, ok := matchLaunchToken(action, s.name, s.tgid); ok && m.Token.ID == row.ID {
				t.Fatalf("row %s matched action %s", row.ID, action)
			}
		}
	}
	m, _ := matchLaunchToken("I", "launchingActivity#3:completed-warm:com.x", 1)
	if m.Number != 3 || m.ReportedType != "warm" || m.Package != "com.x" {
		t.Fatalf("completion arguments %+v", m)
	}
	m, _ = matchLaunchToken("B", fmt.Sprintf(launchFxHLA, "com.b"), 1)
	if m.Bundle != "com.b" {
		t.Fatalf("bundle attachment %+v", m)
	}
	m, _ = matchLaunchToken("B", "DrawFrames setSurfaceName com.x/com.x.Main", 1)
	if m.Package != "com.x" || m.Class != "com.x.Main" {
		t.Fatalf("surface arguments %+v", m)
	}
}

func TestHMC043LaunchTokenTableV1NearMissesNeverMatch(t *testing.T) {
	for _, c := range []struct {
		action, name string
		tgid         int
	}{
		{"B", "ActivityThreadMainX", 1},
		{"B", "xActivityThreadMain", 1},
		{"B", "activity start", 1},
		{"B", "user asked about ActivityThreadMain", 1},
		{"B", "H:H:ActivityThreadMain", 1},
		{"B", "H:void OHOS::Other::MainThread::HandleLaunchAbility(const Want &)", 1},
		{"B", "H:OHOS::AppExecFwk::MainThread::HandleLaunchAbility", 1},
		{"B", "H:void OHOS::AppExecFwk::MainThread::HandleLaunchAbility(", 1},
		{"S", "launching: com.x extra", 1},
		{"S", "launching: com.x/y", 1},
		{"S", "launching: ", 1},
		{"S", "launching:com.x", 1},
		{"B", "performCreate:", 1},
		{"B", "performCreate:a b", 1},
		{"B", "DrawFrames setSurfaceName com.x", 1},
		{"B", "DrawFrames setSurfaceName com.x/", 1},
		{"B", "DrawFrames setSurfaceName /com.x.Main", 1},
		{"B", "DrawFrames setSurfaceName com.x/a/b", 1},
		{"B", "Choreographer#doFrame", 1},
		{"B", "Choreographer#doFrame 1a", 1},
		{"B", "Choreographer#doFrame 1234567890", 1},
		{"B", fmt.Sprintf(launchFxVsync, 77), 78},
		{"B", "H:ReceiveVsync name:rs_77", 77},
		{"B", "H:ReceiveVsync name:WM_", 77},
		{"B", "H:RSJankStats::ReportEventFirstFrame app pid 0", 1},
		{"B", "H:RSJankStats::ReportEventFirstFrame in RSBackgroundThread", 1},
		{"I", "launchingActivity#3:completed-warm", 1},
		{"I", "launchingActivity#3:done-warm:com.x", 1},
		{"I", "launchingActivity#3:finished--warm:com.x", 1},
		{"I", "launchingActivity#x:completed-warm:com.x", 1},
		{"I", "launchingActivity#3:completed-:com.x", 1},
		{"I", "launchingActivity#3:completed-warm:com.x/y", 1},
		{"B", "reportFullyDrawn() for ", 1},
		{"B", "H:JSPandaFileManager::LoadJSPandaFileSecure:", 1},
		{"", "ActivityThreadMain", 1},
		{"SF", "launching: com.x", 1},
		{"B", "", 1},
		{"B", "H:", 1},
		{"B", "(const Want &)##com.x", 1},
		{"B", "H: void (const Want &)", 1},
	} {
		if m, ok := matchLaunchToken(c.action, c.name, c.tgid); ok {
			t.Fatalf("%s %q matched %s", c.action, c.name, m.Token.ID)
		}
	}
}

// newRecord is the single scope gate: every token the assembly attributes by
// the leader's own record sequence (anchors, instance and generation phases,
// endpoints read from a generation) is leader scope, and no row has an empty
// text (an empty qualified name can never match).
func TestHMC043LaunchTokenTableV1LeaderSequenceTokensAreLeaderScope(t *testing.T) {
	leaderSequence := map[launchTokenID]bool{
		launchTokHandleLaunchAbility: true, launchTokExtensionTransaction: true,
		launchTokActivityThreadMain: true, launchTokActivityStart: true,
		launchTokSelfSurface: true, launchTokHandleLaunchApp: true,
		launchTokReceiveVsyncWM: true, launchTokDoFrame: true,
		launchTokPerformCreate: true, launchTokReportFullyDrawn: true,
	}
	for _, set := range []map[launchTokenID]bool{launchGenerationPhaseTokens, launchNativeInstancePhaseTokens, launchProcessInstancePhaseTokens, launchActivityPhaseTokens} {
		for id := range set {
			leaderSequence[id] = true
		}
	}
	for _, row := range launchTokenTableV1 {
		if row.Text == "" {
			t.Fatalf("row %s has an empty text", row.ID)
		}
		if leaderSequence[row.ID] && row.Scope != launchScopeLeader {
			t.Fatalf("row %s is attributed by the leader sequence but has scope %s", row.ID, row.Scope)
		}
	}
}
