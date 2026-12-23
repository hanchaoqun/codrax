package types

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	gotypes "go/types"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// executed_command_outcome_consumer_census_test.go — fold-in round four,
// finding K (colleague_merge_audit §40.36): the ExecutedCommand.Outcome set
// is closed AND total on the consumer side. Every `switch` over the field —
// in this package and in the tool / orchestrator / writeflow consumers —
// enumerates every declared ExecutedCommandOutcome* member explicitly
// through the typed constants; a `default` arm may exist only for labels
// outside the set, which the enumeration makes structurally unreachable for
// members. The census is bound to the real declaration (the constant block
// of test_surface.go, cross-checked against AllExecutedCommandOutcomes) and
// to the real switch statements (go/ast over the non-test files), so:
//   - a new member that a consumer switch does not name is red;
//   - a member spelled as a string literal in any consumer switch is red;
//   - a switch over Outcome that is not registered below is red (a new
//     consumer must join the census), and a stale registration is red.
//
// Every switch that LOOKS like an Outcome switch (its tag reads a field
// named Outcome or a local named outcome, or a case names a member constant)
// must be registered with its domain, so the reader sees which field each
// one reads. Fold-in round five, finding FF: the detected shapes also
// include a switch with an init-statement tag (`switch o := cmd.Outcome; o`),
// a tagless switch whose cases compare `.Outcome` with == / !=, a switch
// whose tag is a call to a same-package helper whose body returns
// `.Outcome`, and a map lookup indexed by `.Outcome` (the map's keys are
// its case list — resolved from the map composite literal, red when the
// map cannot be resolved). Fold-in round six: `.Outcome` taint propagates
// through local assignments (`o := cmd.Outcome; switch o` / `rank[o]` is
// an Outcome consumer whatever the local is called), the scan root is the
// repository root plus internal/ and cmd/ (matching the producer census —
// internal/agent already consumes cmd.Outcome), and plain if-chain
// equality comparisons of `.Outcome` (or a tainted local) against a
// non-empty string literal are findings too: a member literal is red
// everywhere outside the other domain, and in the command domain an
// out-of-set literal is red as well. Comparisons against `""` (the unset
// zero value), against member constants, or against non-literal
// expressions do not create a finding on their own. Domains:
//   - command: ExecutedCommand.Outcome — total enumeration required;
//   - diagnostic: VerificationDiagnostic.Outcome, which carries the command
//     label for command-derived diagnostics and probe status words
//     otherwise — member literals banned, totality not required;
//   - catalog: tracecatalog.Outcome — each individual finding must resolve
//     to the real package-level enum field, not merely share its spelling;
//   - other: an unrelated field or local that happens to share the name
//     (the probe status envelope's Outcome, the controller apply-transition
//     outcome) — registration only, so the census never mistakes it for a
//     command consumer and a new command consumer cannot hide among them.

type outcomeSwitchDomain int

const (
	outcomeDomainCommand outcomeSwitchDomain = iota
	outcomeDomainDiagnostic
	outcomeDomainOther
	// Unlike the legacy other domain, each finding must independently prove
	// that its receiver is the actual tracecatalog.Outcome enum.
	outcomeDomainCatalog
)

type outcomeSwitchRegistration struct {
	dir, file, fn string
	domain        outcomeSwitchDomain
}

var registeredOutcomeSwitches = []outcomeSwitchRegistration{
	{dir: "internal/context", file: "trace_catalog.go", fn: "formatTraceCatalogs", domain: outcomeDomainCatalog},
	{dir: "internal/tool", file: "trace_catalog_navigation.go", fn: "traceCatalogCounts", domain: outcomeDomainCatalog},
	{dir: "internal/tracecatalog", file: "query.go", fn: "validateCompletion", domain: outcomeDomainCatalog},
	{dir: "internal/tracecatalog", file: "representatives.go", fn: "countRepresentativeMember", domain: outcomeDomainCatalog},
	{dir: "internal/tracecatalog", file: "execution.go", fn: "CurrentExecution", domain: outcomeDomainCatalog},
	{dir: "internal/tracecatalog", file: "execution_navigation.go", fn: "NavigationQueries", domain: outcomeDomainCatalog},
	{dir: "internal/tracecatalog", file: "execution_navigation.go", fn: "SpecificationGroups", domain: outcomeDomainCatalog},
	{dir: "internal/types", file: "runtime_measurement_acquisition_status.go", fn: "runtimeMeasurementAcquisitionSide", domain: outcomeDomainCatalog},
	{dir: "internal/agent", file: "planner.go", fn: "plannerProbeRepairAdvice", domain: outcomeDomainCommand},
	{dir: "internal/types", file: "change_plan.go", fn: "executedCommandUnavailableReasonCode"},
	{dir: "internal/types", file: "change_plan.go", fn: "executedCommandFailed"},
	{dir: "internal/types", file: "verification_proof_profile.go", fn: "verificationProofCommandUnavailableReasonCode"},
	{dir: "internal/types", file: "verification_proof_profile.go", fn: "verificationProofCommandClass"},
	{dir: "internal/types", file: "verification_probe_target_execution.go", fn: "verificationProbeTargetBaselineCommand"},
	{dir: "internal/tool", file: "run_tests.go", fn: "failureKindFromExecutedCommand"},
	{dir: "internal/tool", file: "run_tests.go", fn: "verificationDiagnosticClass"},
	{dir: "internal/tool", file: "run_tests.go", fn: "verificationProbeBaselineCommandCounts"},
	{dir: "internal/tool", file: "run_tests.go", fn: "verificationConfidenceFromCommand"},
	{dir: "internal/tool", file: "run_tests.go", fn: "makeResourceExhaustionReport"},
	// Fold-in round five, finding FF: found by the tagless-switch shape
	// detector and rewritten as an explicit member switch.
	{dir: "internal/tool", file: "run_tests_changed_path_coverage.go", fn: "changedPathCoverageFromCommands"},
	{dir: "internal/tool", file: "run_tests_verification_probe.go", fn: "runPlanVerificationProbes"},
	{dir: "internal/orchestrator", file: "write_controller_scheduler.go", fn: "verifyCoverageCommandCoversPath"},
	{dir: "internal/orchestrator", file: "write_verify_render.go", fn: "reportUntriedRunnableCandidate"},
	{dir: "internal/writeflow", file: "no_change_replan.go", fn: "verifyFailureDiagnosticUnavailableReasonCode", domain: outcomeDomainDiagnostic},
	{dir: "internal/writeflow", file: "no_change_replan.go", fn: "verifyFailureDiagnosticLooksFailed", domain: outcomeDomainDiagnostic},
	// Probe status envelope words (passed / assertion_failed / import_error …).
	{dir: "internal/tool", file: "run_tests_verification_probe.go", fn: "runPythonVerificationProbe", domain: outcomeDomainOther},
	{dir: "internal/tool", file: "run_tests_verification_probe.go", fn: "runExternalVerificationProbe", domain: outcomeDomainOther},
	{dir: "internal/tool", file: "run_tests_verification_probe.go", fn: "inlineVerificationProbeReasonCode", domain: outcomeDomainOther},
	{dir: "internal/tool", file: "run_tests_verification_probe.go", fn: "pythonVerificationProbeReasonCode", domain: outcomeDomainOther},
	{dir: "internal/tool", file: "run_tests_verification_probe.go", fn: "pythonVerificationProbeImportDiagnostics", domain: outcomeDomainOther},
	// Controller apply-transition outcome (writeControllerApplyTransition*).
	{dir: "internal/orchestrator", file: "write_controller_scheduler.go", fn: "runWriteControllerWorkflow", domain: outcomeDomainOther},
	// Fold-in round six: consumers surfaced by the repo-wide scan, the
	// taint lane and the comparison lane — each inspected and none a
	// hidden command consumer.
	// The diagnostic dedup key joins diag.Outcome into a composite string;
	// the seen[key] lookups are Outcome-tainted map lookups.
	{dir: "internal/tool", file: "run_tests.go", fn: "mergeVerificationDiagnostics", domain: outcomeDomainDiagnostic},
	// B1561: exact diagnostic observed_failure selects advisory display only;
	// it is not a new ExecutedCommand classification or assertion authority.
	{dir: "internal/types", file: "verification_failure_observation.go", fn: "CurrentReportFailureObservations", domain: outcomeDomainDiagnostic},
	// Pytest case outcome words (passed / skipped / PASSED / XFAIL …).
	{dir: "internal/tool", file: "run_tests_parsers.go", fn: "parsePytestJSONReportBytes", domain: outcomeDomainOther},
	{dir: "internal/tool", file: "run_tests_parsers.go", fn: "parsePytestTextCaseRows", domain: outcomeDomainOther},
	// Hint-injection evaluation outcome (OutcomeInjectHint …).
	{dir: "internal/agent", file: "agent.go", fn: "execute", domain: outcomeDomainOther},
	// A shader-cache observation, not the outcome of an executed command.
	{dir: "internal/tracequery", file: "frame_operations.go", fn: "frameOperations", domain: outcomeDomainOther},
	// Answer-document patch outcome metadata words.
	{dir: "internal/agent", file: "answer_document_evaluator.go", fn: "answerDocPatchCapabilityHintKey", domain: outcomeDomainOther},
	// profilerPluginOutcome enum (an int-typed frame-outcome lane whose
	// receiver / range locals are named outcome).
	{dir: "internal/hitraceconv", file: "profiler_container_diagnostics.go", fn: "label", domain: outcomeDomainOther},
	{dir: "internal/hitraceconv", file: "profiler_container_diagnostics.go", fn: "observeAcceptedContext", domain: outcomeDomainOther},
	{dir: "internal/hitraceconv", file: "profiler_container_diagnostics.go", fn: "materialize", domain: outcomeDomainOther},
	{dir: "internal/hitraceconv", file: "profiler_container_diagnostics.go", fn: "profilerPluginBucketSkippedSummary", domain: outcomeDomainOther},
	// Behavior-contract expected-outcome strings (range local named outcome).
	{dir: "internal/types", file: "write_behavior_contract.go", fn: "normalizeWriteBehaviorContractsReserving", domain: outcomeDomainOther},
}

// outcomeConsumerScanDirs walks the same scan root as the producer census
// (fold-in round six): the repository root's own files, internal/ and cmd/
// recursively — keyed by the repo-root-relative label the registry uses.
// eval/ holds fixture repos with deliberately broken Go and is never
// scanned; testdata and dot directories are skipped.
func outcomeConsumerScanDirs(t *testing.T) map[string]string {
	t.Helper()
	root := filepath.Join("..", "..")
	dirs := map[string]string{".": root}
	for _, sub := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, sub), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				return nil
			}
			if name := d.Name(); name == "testdata" || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			dirs[filepath.ToSlash(rel)] = path
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return dirs
}

const outcomeConsumerConstPrefix = "ExecutedCommandOutcome"

// declaredOutcomeMembers reads the closed set from the constant block of
// test_surface.go (name → value).
func declaredOutcomeMembers(t *testing.T) map[string]string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "test_surface.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if !strings.HasPrefix(name.Name, outcomeConsumerConstPrefix) || i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok {
					t.Fatalf("%s must be a string literal", name.Name)
				}
				value, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				out[name.Name] = value
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("no ExecutedCommandOutcome* constants declared in test_surface.go")
	}
	return out
}

// outcomeMemberName resolves a case expression to a member constant name.
func outcomeMemberName(expr ast.Expr) (string, bool) {
	switch v := expr.(type) {
	case *ast.SelectorExpr:
		if pkg, ok := v.X.(*ast.Ident); ok && pkg.Name == "types" && strings.HasPrefix(v.Sel.Name, outcomeConsumerConstPrefix) {
			return v.Sel.Name, true
		}
	case *ast.Ident:
		if strings.HasPrefix(v.Name, outcomeConsumerConstPrefix) {
			return v.Name, true
		}
	case *ast.ParenExpr:
		return outcomeMemberName(v.X)
	}
	return "", false
}

// outcomeSwitchTagMentionsOutcome reports whether a switch tag reads the
// Outcome field (directly, through strings.TrimSpace, through a local
// named outcome, or — fold-in round six — through any Outcome-tainted
// local, whatever its name).
func outcomeSwitchTagMentionsOutcome(tag ast.Expr, tainted map[string]bool) bool {
	switch v := tag.(type) {
	case nil:
		return false
	case *ast.SelectorExpr:
		return v.Sel.Name == "Outcome"
	case *ast.Ident:
		return v.Name == "outcome" || tainted[v.Name]
	case *ast.CallExpr:
		for _, arg := range v.Args {
			if outcomeSwitchTagMentionsOutcome(arg, tainted) {
				return true
			}
		}
	case *ast.ParenExpr:
		return outcomeSwitchTagMentionsOutcome(v.X, tainted)
	}
	return false
}

// outcomeExprReadsOutcome reports whether any part of expr reads `.Outcome`
// or an Outcome-tainted local (the taint feeder test).
func outcomeExprReadsOutcome(expr ast.Expr, tainted map[string]bool) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.SelectorExpr:
			if v.Sel.Name == "Outcome" {
				found = true
			}
		case *ast.Ident:
			if v.Name == "outcome" || tainted[v.Name] {
				found = true
			}
		}
		return !found
	})
	return found
}

// outcomeTaintedLocals computes, to a fixpoint, the locals of one body fed
// (transitively) from an `.Outcome` read through plain assignments or var
// declarations (fold-in round six): `o := cmd.Outcome; switch o` and
// `rank[o]` are Outcome consumers whatever the local is called.
func outcomeTaintedLocals(body *ast.BlockStmt) map[string]bool {
	tainted := map[string]bool{}
	for i := 0; i < 32; i++ {
		changed := false
		mark := func(name string, feeder ast.Expr) {
			if name == "_" || tainted[name] || !outcomeExprReadsOutcome(feeder, tainted) {
				return
			}
			tainted[name] = true
			changed = true
		}
		ast.Inspect(body, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.AssignStmt:
				if len(v.Lhs) != len(v.Rhs) {
					return true
				}
				for i, lhs := range v.Lhs {
					if ident, ok := lhs.(*ast.Ident); ok {
						mark(ident.Name, v.Rhs[i])
					}
				}
			case *ast.ValueSpec:
				for i, name := range v.Names {
					if i < len(v.Values) {
						mark(name.Name, v.Values[i])
					}
				}
			}
			return true
		})
		if !changed {
			return tainted
		}
	}
	return tainted
}

type outcomeSwitchFinding struct {
	dir, file, fn string
	pos           string
	// comparison marks an if-chain equality finding (fold-in round six):
	// registration and the literal rules apply, totality does not — an
	// if-chain is not required to enumerate the members.
	comparison   bool
	catalogTyped bool
	members      map[string]bool
	violations   []string
	// outOfSet lists comparisons against non-member, non-empty literals;
	// they are violations only in the command domain (the diagnostic and
	// probe-status lanes legitimately compare against their own words).
	outOfSet []string
}

const outcomeCatalogImportPath = "github.com/hanchaoqun/codrax/internal/tracecatalog"

// Only types and the catalog need real module imports to resolve this domain;
// unrelated dependencies may remain unresolved. An unresolved expression is
// never catalogTyped and cannot use the domain exemption. The source importer
// resolves the entire real types import closure, including tracecatalog.
type outcomeCatalogImporter struct {
	real  gotypes.Importer
	fakes map[string]*gotypes.Package
}

func (i *outcomeCatalogImporter) Import(path string) (*gotypes.Package, error) {
	first := strings.Split(path, "/")[0]
	if !strings.Contains(first, ".") || path == outcomeCatalogImportPath || path == "github.com/hanchaoqun/codrax/internal/types" {
		return i.real.Import(path)
	}
	if p := i.fakes[path]; p != nil {
		return p, nil
	}
	p := gotypes.NewPackage(path, path[strings.LastIndex(path, "/")+1:])
	p.MarkComplete()
	i.fakes[path] = p
	return p, nil
}

func outcomeCatalogTypes(fset *token.FileSet, dir string, files map[string]*ast.File, registry []outcomeSwitchRegistration) *gotypes.Info {
	wanted := false
	for _, reg := range registry {
		wanted = wanted || reg.dir == dir && reg.domain == outcomeDomainCatalog
	}
	if !wanted {
		return nil
	}
	var names []string
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var astFiles []*ast.File
	for _, name := range names {
		astFiles = append(astFiles, files[name])
	}
	info := &gotypes.Info{Types: map[ast.Expr]gotypes.TypeAndValue{}, Uses: map[*ast.Ident]gotypes.Object{}}
	conf := gotypes.Config{
		Importer:    &outcomeCatalogImporter{real: importer.ForCompiler(fset, "source", nil), fakes: map[string]*gotypes.Package{}},
		FakeImportC: true,
		Error:       func(error) {}, // incomplete unrelated imports never authorize a finding
	}
	_, _ = conf.Check("github.com/hanchaoqun/codrax/"+dir, fset, astFiles, info)
	return info
}

// Registered catalog consumers read the enum field directly or iterate a
// literal list of the package's enum constants, optionally converting a field
// to a string histogram key. More complex shapes
// remain fail-closed; registering a function does not exempt command reads in it.
func outcomeIsCatalogField(expr ast.Expr, info *gotypes.Info) bool {
	if info == nil || expr == nil {
		return false
	}
	if paren, ok := expr.(*ast.ParenExpr); ok {
		return outcomeIsCatalogField(paren.X, info)
	}
	if id, ok := expr.(*ast.Ident); ok && id.Obj != nil {
		declaration, ok := id.Obj.Decl.(*ast.AssignStmt)
		if !ok || declaration.Tok != token.DEFINE || len(declaration.Lhs) != 2 || len(declaration.Rhs) != 1 {
			return false
		}
		// go/parser binds a range value to its synthetic `:= range X`
		// assignment; ordinary aliases/casts cannot satisfy this shape.
		rangeValue, ok := declaration.Rhs[0].(*ast.UnaryExpr)
		if !ok || rangeValue.Op != token.RANGE {
			return false
		}
		values, ok := rangeValue.X.(*ast.CompositeLit)
		if !ok || len(values.Elts) == 0 {
			return false
		}
		for _, element := range values.Elts {
			constant, ok := element.(*ast.SelectorExpr)
			if !ok {
				return false
			}
			declared, ok := info.Uses[constant.Sel].(*gotypes.Const)
			if !ok || declared.Pkg() == nil || declared.Pkg().Path() != outcomeCatalogImportPath || !outcomeIsCatalogEnum(info.TypeOf(constant)) {
				return false
			}
		}
		return outcomeIsCatalogEnum(info.TypeOf(id))
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		id, ok := call.Fun.(*ast.Ident)
		return ok && info.Uses[id] == gotypes.Universe.Lookup("string") && len(call.Args) == 1 && outcomeIsCatalogField(call.Args[0], info)
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Outcome" {
		return false
	}
	return outcomeIsCatalogEnum(info.TypeOf(sel))
}

func outcomeIsCatalogEnum(value gotypes.Type) bool {
	named, ok := value.(*gotypes.Named)
	return ok && named.Obj().Name() == "Outcome" && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == outcomeCatalogImportPath && named.Obj().Pkg().Scope().Lookup("Outcome") == named.Obj() && named.Underlying() == gotypes.Typ[gotypes.String]
}

// outcomeTagHelperReturnsOutcome reports whether tag is a call to a
// same-scan helper whose body returns an expression reading `.Outcome`
// (fold-in round five, finding FF: a helper-call tag is an Outcome switch).
func outcomeTagHelperReturnsOutcome(tag ast.Expr, helpers map[string]*ast.FuncDecl, helperTaint func(*ast.FuncDecl) map[string]bool) bool {
	call, ok := tag.(*ast.CallExpr)
	if !ok {
		return false
	}
	name := ""
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		name = fun.Name
	case *ast.SelectorExpr:
		name = fun.Sel.Name
	}
	fd, ok := helpers[name]
	if !ok || fd.Body == nil {
		return false
	}
	tainted := helperTaint(fd)
	returnsOutcome := false
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if ret, ok := n.(*ast.ReturnStmt); ok {
			for _, res := range ret.Results {
				if outcomeSwitchTagMentionsOutcome(res, tainted) {
					returnsOutcome = true
				}
			}
		}
		return true
	})
	return returnsOutcome
}

// outcomeCaseExprComparisons walks one tagless-switch case expression and
// yields the comparison partners of every `.Outcome` == / != operand
// (fold-in round five, finding FF).
func outcomeCaseExprComparisons(expr ast.Expr, tainted map[string]bool, visit func(partner ast.Expr)) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		bin, ok := n.(*ast.BinaryExpr)
		if !ok || (bin.Op != token.EQL && bin.Op != token.NEQ) {
			return true
		}
		if outcomeSwitchTagMentionsOutcome(bin.X, tainted) {
			found = true
			visit(bin.Y)
		}
		if outcomeSwitchTagMentionsOutcome(bin.Y, tainted) {
			found = true
			visit(bin.X)
		}
		return true
	})
	return found
}

// outcomeSwitchesIn scans parsed files for switches over Outcome — plain
// tags, init-statement tags, tagless equality switches, helper-call tags —
// and for map lookups indexed by Outcome, and returns one finding per
// consumer (attributed to the enclosing declaration).
func outcomeSwitchesIn(fset *token.FileSet, dir string, files map[string]*ast.File, members map[string]string, typeInfo ...*gotypes.Info) []outcomeSwitchFinding {
	var info *gotypes.Info
	if len(typeInfo) == 1 {
		info = typeInfo[0]
	}
	byValue := map[string]string{}
	for name, value := range members {
		byValue[value] = name
	}
	helpers := map[string]*ast.FuncDecl{}
	for _, file := range files {
		for _, decl := range file.Decls {
			if fd, ok := decl.(*ast.FuncDecl); ok && fd.Body != nil {
				helpers[fd.Name.Name] = fd
			}
		}
	}
	taintCache := map[*ast.FuncDecl]map[string]bool{}
	taintOf := func(fd *ast.FuncDecl) map[string]bool {
		if cached, ok := taintCache[fd]; ok {
			return cached
		}
		tainted := outcomeTaintedLocals(fd.Body)
		taintCache[fd] = tainted
		return tainted
	}
	// classify records a member constant, a member-valued string literal
	// (violation), or nothing, for one case/key/comparison expression.
	classify := func(finding *outcomeSwitchFinding, expr ast.Expr, literals *[]string) bool {
		if name, ok := outcomeMemberName(expr); ok {
			finding.members[name] = true
			return true
		}
		if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			value, err := strconv.Unquote(lit.Value)
			if err == nil {
				if name, member := byValue[value]; member {
					*literals = append(*literals, "member "+name+" spelled as the literal "+lit.Value+" at "+fset.Position(lit.Pos()).String())
				}
			}
		}
		return false
	}
	var out []outcomeSwitchFinding
	for fileName, file := range files {
		// Package-level map tables, for map-lookup key resolution.
		packageMaps := map[string]*ast.CompositeLit{}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, name := range vs.Names {
					if i < len(vs.Values) {
						if lit, ok := vs.Values[i].(*ast.CompositeLit); ok {
							if _, isMap := lit.Type.(*ast.MapType); isMap {
								packageMaps[name.Name] = lit
							}
						}
					}
				}
			}
		}
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			tainted := taintOf(fd)
			localMaps := map[string]*ast.CompositeLit{}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if assign, ok := n.(*ast.AssignStmt); ok && len(assign.Lhs) == len(assign.Rhs) {
					for i, lhs := range assign.Lhs {
						ident, isIdent := lhs.(*ast.Ident)
						if !isIdent {
							continue
						}
						if lit, isLit := assign.Rhs[i].(*ast.CompositeLit); isLit {
							if _, isMap := lit.Type.(*ast.MapType); isMap {
								localMaps[ident.Name] = lit
							}
						}
					}
				}
				return true
			})
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				switch v := n.(type) {
				case *ast.SwitchStmt:
					finding := outcomeSwitchFinding{dir: dir, file: fileName, fn: fd.Name.Name, pos: fset.Position(v.Pos()).String(), members: map[string]bool{}}
					finding.catalogTyped = outcomeIsCatalogField(v.Tag, info)
					isOutcome := outcomeSwitchTagMentionsOutcome(v.Tag, tainted)
					// Init-statement tag: `switch o := cmd.Outcome; o`.
					if init, ok := v.Init.(*ast.AssignStmt); ok {
						for _, rhs := range init.Rhs {
							if outcomeSwitchTagMentionsOutcome(rhs, tainted) {
								isOutcome = true
							}
						}
					}
					// Helper-call tag returning the outcome.
					if outcomeTagHelperReturnsOutcome(v.Tag, helpers, taintOf) {
						isOutcome = true
					}
					var literals []string
					for _, stmt := range v.Body.List {
						clause, ok := stmt.(*ast.CaseClause)
						if !ok {
							continue
						}
						for _, expr := range clause.List {
							if v.Tag == nil {
								// Tagless switch: cases are boolean
								// expressions; comparisons with `.Outcome`
								// make it an Outcome switch and their
								// partners are the case labels.
								if outcomeCaseExprComparisons(expr, tainted, func(partner ast.Expr) {
									classify(&finding, partner, &literals)
								}) {
									isOutcome = true
								}
								continue
							}
							if classify(&finding, expr, &literals) {
								isOutcome = true
							}
						}
					}
					if !isOutcome {
						return true
					}
					finding.violations = append(finding.violations, literals...)
					out = append(out, finding)
					return true
				case *ast.IndexExpr:
					// Map lookup keyed by the outcome (fold-in round five,
					// finding FF): the map's keys are the case list.
					if !outcomeSwitchTagMentionsOutcome(v.Index, tainted) {
						return true
					}
					finding := outcomeSwitchFinding{dir: dir, file: fileName, fn: fd.Name.Name, pos: fset.Position(v.Pos()).String(), members: map[string]bool{}}
					finding.catalogTyped = outcomeIsCatalogField(v.Index, info)
					var literals []string
					mapLit := (*ast.CompositeLit)(nil)
					if ident, ok := v.X.(*ast.Ident); ok {
						if lit, found := localMaps[ident.Name]; found {
							mapLit = lit
						} else if lit, found := packageMaps[ident.Name]; found {
							mapLit = lit
						}
					} else if lit, ok := v.X.(*ast.CompositeLit); ok {
						if _, isMap := lit.Type.(*ast.MapType); isMap {
							mapLit = lit
						}
					}
					if mapLit == nil {
						literals = append(literals, "map lookup keyed by ExecutedCommand.Outcome over a map the census cannot resolve to a composite literal")
					} else {
						for _, elt := range mapLit.Elts {
							if kv, ok := elt.(*ast.KeyValueExpr); ok {
								classify(&finding, kv.Key, &literals)
							}
						}
					}
					finding.violations = append(finding.violations, literals...)
					out = append(out, finding)
					return true
				}
				return true
			})
			// Plain if-chain comparisons (fold-in round six): equality of
			// `.Outcome` (or a tainted local) with a non-empty string
			// literal is a finding — one per function, registration and the
			// literal rules apply, totality does not. Comparisons already
			// routed through a tagless switch's case list are skipped here.
			handled := map[*ast.BinaryExpr]bool{}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				sw, ok := n.(*ast.SwitchStmt)
				if !ok || sw.Tag != nil {
					return true
				}
				for _, stmt := range sw.Body.List {
					clause, ok := stmt.(*ast.CaseClause)
					if !ok {
						continue
					}
					for _, expr := range clause.List {
						ast.Inspect(expr, func(m ast.Node) bool {
							if bin, ok := m.(*ast.BinaryExpr); ok {
								handled[bin] = true
							}
							return true
						})
					}
				}
				return true
			})
			comp := outcomeSwitchFinding{dir: dir, file: fileName, fn: fd.Name.Name, comparison: true, members: map[string]bool{}}
			compFound := false
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				bin, ok := n.(*ast.BinaryExpr)
				if !ok || (bin.Op != token.EQL && bin.Op != token.NEQ) || handled[bin] {
					return true
				}
				var partners []ast.Expr
				if outcomeSwitchTagMentionsOutcome(bin.X, tainted) {
					partners = append(partners, bin.Y)
				}
				if outcomeSwitchTagMentionsOutcome(bin.Y, tainted) {
					partners = append(partners, bin.X)
				}
				for _, partner := range partners {
					if name, ok := outcomeMemberName(partner); ok {
						comp.members[name] = true
						continue
					}
					lit, ok := partner.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					value, err := strconv.Unquote(lit.Value)
					if err != nil || value == "" {
						continue // "" is the unset zero value
					}
					if comp.pos == "" {
						comp.pos = fset.Position(bin.Pos()).String()
					}
					compFound = true
					if name, member := byValue[value]; member {
						comp.violations = append(comp.violations, "member "+name+" spelled as the literal "+lit.Value+" at "+fset.Position(lit.Pos()).String())
					} else {
						comp.outOfSet = append(comp.outOfSet, "comparison of ExecutedCommand.Outcome with the out-of-set literal "+lit.Value+" at "+fset.Position(lit.Pos()).String()+" (members must use the typed constants; out-of-set command labels do not exist)")
					}
				}
				return true
			})
			if compFound {
				out = append(out, comp)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].pos < out[j].pos })
	return out
}

func parseOutcomeConsumerDir(t *testing.T, dir string) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]*ast.File{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files[e.Name()] = file
	}
	return fset, files
}

// outcomeCensusCheck applies the registry rules to a scan; it is shared by
// the live census and the self-red probes.
func outcomeCensusCheck(findings []outcomeSwitchFinding, registry []outcomeSwitchRegistration, members map[string]string) []string {
	var problems []string
	matched := map[int]bool{}
	for _, f := range findings {
		key := f.dir + "/" + f.file + ":" + f.fn
		idx := -1
		for i, reg := range registry {
			if reg.dir == f.dir && reg.file == f.file && reg.fn == f.fn {
				idx = i
			}
		}
		if idx < 0 {
			kind := "switch over"
			if f.comparison {
				kind = "comparison of"
			}
			problems = append(problems, f.pos+": "+kind+" ExecutedCommand.Outcome in "+key+" is not registered in the consumer census")
			continue
		}
		matched[idx] = true
		if registry[idx].domain == outcomeDomainCatalog {
			if !f.catalogTyped || len(f.members) != 0 {
				problems = append(problems, f.pos+": catalog-domain consumer in "+key+" does not resolve exclusively to the declared tracecatalog.Outcome field")
			}
			continue
		}
		if registry[idx].domain == outcomeDomainOther {
			continue
		}
		for _, v := range f.violations {
			problems = append(problems, f.pos+": "+v)
		}
		if registry[idx].domain == outcomeDomainDiagnostic {
			continue
		}
		// Out-of-set literal comparisons are red only in the command domain
		// (fold-in round six); an if-chain finding has no totality duty.
		for _, v := range f.outOfSet {
			problems = append(problems, f.pos+": "+v)
		}
		if f.comparison {
			continue
		}
		var missing []string
		for name := range members {
			if !f.members[name] {
				missing = append(missing, name)
			}
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			problems = append(problems, f.pos+": switch in "+key+" does not enumerate the members "+strings.Join(missing, ", ")+" (a default arm must be unreachable for members)")
		}
	}
	for i, reg := range registry {
		if !matched[i] {
			problems = append(problems, "stale registration: no switch over ExecutedCommand.Outcome found in "+reg.dir+"/"+reg.file+":"+reg.fn)
		}
	}
	return problems
}

func TestEveryExecutedCommandOutcomeConsumerSwitchEnumeratesTheClosedSet(t *testing.T) {
	members := declaredOutcomeMembers(t)
	// The runtime member list is exactly the declaration.
	all := AllExecutedCommandOutcomes()
	if len(all) != len(members) {
		t.Fatalf("AllExecutedCommandOutcomes has %d members, %d constants declared", len(all), len(members))
	}
	seenValue := map[string]bool{}
	for _, value := range all {
		if seenValue[value] {
			t.Fatalf("AllExecutedCommandOutcomes repeats %q", value)
		}
		seenValue[value] = true
	}
	for name, value := range members {
		if !seenValue[value] {
			t.Fatalf("AllExecutedCommandOutcomes lacks %s (%q)", name, value)
		}
	}
	var findings []outcomeSwitchFinding
	scanDirs := outcomeConsumerScanDirs(t)
	if len(scanDirs) < 20 {
		t.Fatalf("consumer census scanned only %d directories; the scan root must cover internal/ and cmd/", len(scanDirs))
	}
	var labels []string
	for label := range scanDirs {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	for _, label := range labels {
		fset, files := parseOutcomeConsumerDir(t, scanDirs[label])
		if len(files) == 0 {
			continue
		}
		info := outcomeCatalogTypes(fset, label, files, registeredOutcomeSwitches)
		findings = append(findings, outcomeSwitchesIn(fset, label, files, members, info)...)
	}
	if len(findings) < len(registeredOutcomeSwitches) {
		t.Fatalf("found %d Outcome switches, fewer than the %d registered", len(findings), len(registeredOutcomeSwitches))
	}
	for _, problem := range outcomeCensusCheck(findings, registeredOutcomeSwitches, members) {
		t.Error(problem)
	}
}

// The decision table of the typed classifiers over every member (the
// default arms are structurally unreachable for members — pinned above —
// and the per-member decisions are pinned here, including the three
// main-snapshot baseline evidence rows that used to fall into the
// conservative default of executedCommandFailed).
func TestExecutedCommandOutcomeClassifiersDecideEveryMember(t *testing.T) {
	type decision struct {
		failedExit0, failedExit1 bool
		unavailable              string
		proofUnavailable         string
	}
	byExit := func(unavailable string) decision {
		return decision{failedExit0: false, failedExit1: true, unavailable: unavailable, proofUnavailable: unavailable}
	}
	never := func() decision { return decision{} }
	always := func(unavailable string) decision {
		return decision{failedExit0: true, failedExit1: true, unavailable: unavailable, proofUnavailable: unavailable}
	}
	want := map[string]decision{
		"":                                    byExit(""),
		ExecutedCommandOutcomeExecuted:        byExit(""),
		ExecutedCommandOutcomeSyntaxPreflight: byExit(""),
		ExecutedCommandOutcomeSyntaxCheckFallback: byExit(""),
		ExecutedCommandOutcomeSuiteContinued:      byExit(""),
		ExecutedCommandOutcomeSuiteSkipped:        byExit(""),
		ExecutedCommandOutcomeSyntheticNoTests:    never(),
		ExecutedCommandOutcomeZeroTests:           never(),
		// Baseline evidence rows: expected_failure_observed is the probe's
		// desired baseline result; not_observed and unavailable weaken proof
		// through the probe_baseline confidence lane — none is a failed
		// command and none is a verification-unavailable reason.
		ExecutedCommandOutcomeExpectedFailureObserved:    never(),
		ExecutedCommandOutcomeExpectedFailureNotObserved: never(),
		ExecutedCommandOutcomeBaselineUnavailable:        never(),
		ExecutedCommandOutcomeRunnerMissing:              always(string(FailureKindRunnerMissing)),
		ExecutedCommandOutcomeNotConfigured:              always(string(FailureKindRunnerMissing)),
		ExecutedCommandOutcomeTimeout:                    always(""),
		ExecutedCommandOutcomeOOM:                        always(""),
		ExecutedCommandOutcomeCPULimit:                   always(""),
		ExecutedCommandOutcomeParserError:                {failedExit0: true, failedExit1: true, unavailable: "", proofUnavailable: string(FailureKindParserError)},
		ExecutedCommandOutcomeProbeConfigError:           always(""),
		ExecutedCommandOutcomeExpectedStdoutMissing:      always(""),
		// Patch-review lane (fold-in round five, finding CC): always a failed
		// command, never an unavailable reason.
		ExecutedCommandOutcomeFailed:   always(""),
		"future_label_outside_the_set": always(""),
	}
	want[ExecutedCommandOutcomeSyntheticNoTests] = decision{unavailable: string(FailureKindNoTests), proofUnavailable: string(FailureKindNoTests)}
	want[ExecutedCommandOutcomeZeroTests] = want[ExecutedCommandOutcomeSyntheticNoTests]
	for _, member := range AllExecutedCommandOutcomes() {
		if _, ok := want[member]; !ok {
			t.Fatalf("decision table lacks member %q", member)
		}
	}
	for outcome, d := range want {
		exit0 := ExecutedCommand{Runner: "rust", WorkingDir: ".", Outcome: outcome, ExitCode: 0}
		exit1 := ExecutedCommand{Runner: "rust", WorkingDir: ".", Outcome: outcome, ExitCode: 101}
		if got := executedCommandFailed(exit0); got != d.failedExit0 {
			t.Errorf("%q exit 0: failed=%v want %v", outcome, got, d.failedExit0)
		}
		if got := executedCommandFailed(exit1); got != d.failedExit1 {
			t.Errorf("%q exit 101: failed=%v want %v", outcome, got, d.failedExit1)
		}
		if got := executedCommandUnavailableReasonCode(exit1); got != d.unavailable {
			t.Errorf("%q: unavailable reason=%q want %q", outcome, got, d.unavailable)
		}
		if got := verificationProofCommandUnavailableReasonCode(exit1, VerificationProofRunnerProject); got != d.proofUnavailable {
			t.Errorf("%q: proof unavailable reason=%q want %q", outcome, got, d.proofUnavailable)
		}
	}
	// Outcome first (fold-in round five, finding BB): the member decides
	// whether the ReasonCode lane is consulted. A verification-unavailable
	// reason code on a launched row classifies it; the same code on a
	// baseline evidence row or on the patch-review row is ignored (their
	// reason lanes are their own); on a label outside the set only the
	// ReasonCode lane can classify.
	const innerProbeReason = "verification_probe_module_not_found"
	for _, member := range []string{ExecutedCommandOutcomeExpectedFailureObserved, ExecutedCommandOutcomeExpectedFailureNotObserved,
		ExecutedCommandOutcomeBaselineUnavailable, ExecutedCommandOutcomeFailed} {
		row := ExecutedCommand{Runner: "verification_probe", Outcome: member, ExitCode: 1, ReasonCode: innerProbeReason}
		if got := executedCommandUnavailableReasonCode(row); got != "" {
			t.Errorf("%q with an out-of-lane ReasonCode: unavailable reason=%q want \"\"", member, got)
		}
		if got := verificationProofCommandUnavailableReasonCode(row, verificationProofCommandClass(row)); got != "" {
			t.Errorf("%q with an out-of-lane ReasonCode: proof unavailable reason=%q want \"\"", member, got)
		}
	}
	for _, member := range []string{"", ExecutedCommandOutcomeExecuted, ExecutedCommandOutcomeParserError, ExecutedCommandOutcomeRunnerMissing,
		ExecutedCommandOutcomeZeroTests, "future_label_outside_the_set"} {
		row := ExecutedCommand{Runner: "verification_probe", Outcome: member, ExitCode: 1, ReasonCode: innerProbeReason}
		if got := executedCommandUnavailableReasonCode(row); got != innerProbeReason {
			t.Errorf("%q keeps the ReasonCode lane: unavailable reason=%q want %q", member, got, innerProbeReason)
		}
	}
	// The proof ledger therefore records a baseline evidence row as covered,
	// never as a failed or unavailable capability — including the real
	// producer shape of a baseline_unavailable row, whose ReasonCode is the
	// baseline family code and whose inner probe reason is the typed
	// BaselineProbeReasonCode detail (the tool package pins the producer
	// itself: run_tests_fold_in5_test.go).
	for _, baseline := range []ExecutedCommand{
		{Runner: "verification_probe", Source: "verification_probe_main_snapshot_baseline",
			Command: "verification_probe_baseline:p", Outcome: ExecutedCommandOutcomeExpectedFailureObserved, ExitCode: 1,
			ReasonCode: "verification_probe_baseline_expected_failure_observed", BaselineProbeReasonCode: "verification_probe_exception"},
		{Runner: "verification_probe", Source: "verification_probe_main_snapshot_baseline",
			Command: "verification_probe_baseline:p", Outcome: ExecutedCommandOutcomeBaselineUnavailable, ExitCode: 1,
			ReasonCode: "verification_probe_baseline_unavailable", BaselineProbeReasonCode: innerProbeReason},
	} {
		report := &ChangeReport{PlanID: "plan-k", Passed: true, VerificationStatus: VerificationStatusPassed, ExecutedCommands: []ExecutedCommand{baseline}}
		ledger := &VerificationProofLedger{}
		ledger.addVerificationReportLedgerItems(nil, report)
		for _, item := range ledger.Capabilities {
			if item.Kind == "executed_command" && item.Status != VerificationProofLedgerItemCovered {
				t.Fatalf("baseline evidence row must not be a failed/unavailable capability: %+v", item)
			}
		}
		if code := report.VerificationUnavailableReasonCode(); code != "" {
			t.Fatalf("baseline evidence row %q taints VerificationUnavailableReasonCode: %q", baseline.Outcome, code)
		}
	}
}

// Self-red: the checker flags a total switch missing a member, a member
// spelled as a literal, an unregistered switch, and a stale registration.
func TestExecutedCommandOutcomeConsumerCatalogDomainIsTyped(t *testing.T) {
	members := map[string]string{"ExecutedCommandOutcomeExecuted": "executed", "ExecutedCommandOutcomeTimeout": "timeout"}
	for _, target := range []struct{ dir, file, fn string }{
		{"internal/context", "trace_catalog.go", "formatTraceCatalogs"},
		{"internal/tool", "trace_catalog_navigation.go", "traceCatalogCounts"},
		{"internal/tracecatalog", "query.go", "validateCompletion"},
		{"internal/tracecatalog", "representatives.go", "countRepresentativeMember"},
		{"internal/tracecatalog", "execution.go", "CurrentExecution"},
		{"internal/tracecatalog", "execution_navigation.go", "NavigationQueries"},
		{"internal/tracecatalog", "execution_navigation.go", "SpecificationGroups"},
	} {
		for _, probe := range []struct {
			name, body string
			red        bool
		}{
			{"catalog_switch", `switch q.Outcome { case cat.OutcomeSuccess: }`, false},
			{"catalog_histogram", `counts := map[string]int{}; counts[string(q.Outcome)]++`, false},
			{"catalog_constant_range_histogram", `counts := map[cat.Outcome]int{}; for _, outcome := range []cat.Outcome{cat.OutcomeSuccess, cat.OutcomeFailure} { _ = counts[outcome] }`, false},
			{"catalog_range_command_cast", `counts := map[cat.Outcome]int{}; for _, outcome := range []cat.Outcome{cat.Outcome(cmd.Outcome)} { _ = counts[outcome] }`, true},
			{"same_function_command_switch", `switch q.Outcome { case cat.OutcomeSuccess: }; switch cmd.Outcome { case "executed": }`, true},
			{"same_function_command_histogram", `counts := map[string]int{}; counts[string(q.Outcome)]++; counts[string(cmd.Outcome)]++`, true},
			{"renamed_command_local", `o := cmd.Outcome; switch o { case "executed": }`, true},
			{"mixed_histogram_key", `key := func(a cat.Outcome, b string) string { return string(a)+b }; counts := map[string]int{}; counts[key(q.Outcome, cmd.Outcome)]++`, true},
			{"same_named_unrelated_enum", `type Outcome string; other := struct{ Outcome Outcome }{}; switch other.Outcome { case "executed": }`, true},
		} {
			t.Run(target.dir+"/"+probe.name, func(t *testing.T) {
				fset := token.NewFileSet()
				src := `package probe
import (
 cat "github.com/hanchaoqun/codrax/internal/tracecatalog"
 "github.com/hanchaoqun/codrax/internal/types"
)
func ` + target.fn + `(q cat.QueryRecord, cmd types.ExecutedCommand) { ` + probe.body + ` }
`
				file, err := parser.ParseFile(fset, target.file, src, 0)
				if err != nil {
					t.Fatal(err)
				}
				files := map[string]*ast.File{target.file: file}
				reg := []outcomeSwitchRegistration{{dir: target.dir, file: target.file, fn: target.fn, domain: outcomeDomainCatalog}}
				info := outcomeCatalogTypes(fset, target.dir, files, reg)
				findings := outcomeSwitchesIn(fset, target.dir, files, members, info)
				problems := outcomeCensusCheck(findings, reg, members)
				if (len(problems) != 0) != probe.red {
					t.Fatalf("red=%t findings=%d problems=%v", probe.red, len(findings), problems)
				}
				if probe.red && !strings.Contains(strings.Join(problems, "\n"), "does not resolve exclusively") {
					t.Fatalf("negative probe failed for the wrong reason: %v", problems)
				}
				if !probe.red && len(outcomeCensusCheck(outcomeSwitchesIn(fset, target.dir, files, members), reg, members)) == 0 {
					t.Fatal("catalog exemption must fail closed without resolved type information")
				}
			})
		}
	}
}

func TestExecutedCommandOutcomeConsumerCensusSelfRed(t *testing.T) {
	members := map[string]string{"ExecutedCommandOutcomeExecuted": "executed", "ExecutedCommandOutcomeTimeout": "timeout"}
	parse := func(src string) (*token.FileSet, map[string]*ast.File) {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "probe.go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		return fset, map[string]*ast.File{"probe.go": file}
	}
	reg := []outcomeSwitchRegistration{{dir: "x", file: "probe.go", fn: "total"}, {dir: "x", file: "probe.go", fn: "mixed", domain: outcomeDomainDiagnostic}}
	t.Run("missing_member_in_total_switch", func(t *testing.T) {
		fset, files := parse(`package x
func total(cmd types.ExecutedCommand) bool {
	switch strings.TrimSpace(cmd.Outcome) {
	case types.ExecutedCommandOutcomeExecuted:
		return true
	default:
		return false
	}
}
func mixed(diag types.VerificationDiagnostic) bool { switch diag.Outcome { case types.ExecutedCommandOutcomeTimeout: return true }; return false }
`)
		problems := outcomeCensusCheck(outcomeSwitchesIn(fset, "x", files, members), reg, members)
		if len(problems) != 1 || !strings.Contains(problems[0], "does not enumerate the members ExecutedCommandOutcomeTimeout") {
			t.Fatalf("problems = %v", problems)
		}
	})
	t.Run("member_spelled_as_literal_even_in_mixed_switch", func(t *testing.T) {
		fset, files := parse(`package x
func total(cmd types.ExecutedCommand) bool {
	switch cmd.Outcome {
	case types.ExecutedCommandOutcomeExecuted, "timeout":
		return true
	}
	return false
}
func mixed(diag types.VerificationDiagnostic) bool { switch diag.Outcome { case "passed", "executed": return true }; return false }
`)
		problems := outcomeCensusCheck(outcomeSwitchesIn(fset, "x", files, members), reg, members)
		joined := strings.Join(problems, "\n")
		if !strings.Contains(joined, `member ExecutedCommandOutcomeTimeout spelled as the literal "timeout"`) ||
			!strings.Contains(joined, `member ExecutedCommandOutcomeExecuted spelled as the literal "executed"`) {
			t.Fatalf("problems = %v", problems)
		}
	})
	t.Run("unregistered_switch_and_stale_registration", func(t *testing.T) {
		fset, files := parse(`package x
func total(cmd types.ExecutedCommand) bool {
	switch cmd.Outcome {
	case types.ExecutedCommandOutcomeExecuted, types.ExecutedCommandOutcomeTimeout:
		return true
	}
	return false
}
func stranger(cmd types.ExecutedCommand) bool {
	switch cmd.Outcome {
	case types.ExecutedCommandOutcomeExecuted, types.ExecutedCommandOutcomeTimeout:
		return true
	}
	return false
}
`)
		problems := outcomeCensusCheck(outcomeSwitchesIn(fset, "x", files, members), reg, members)
		joined := strings.Join(problems, "\n")
		if !strings.Contains(joined, "x/probe.go:stranger is not registered") || !strings.Contains(joined, "stale registration: no switch over ExecutedCommand.Outcome found in x/probe.go:mixed") {
			t.Fatalf("problems = %v", problems)
		}
	})
	// Fold-in round five, finding FF: the four shapes the round-four census
	// could not see are detected — each is red as an unregistered consumer
	// (and its member literals are red once registered).
	t.Run("init_statement_tag_switch_is_detected", func(t *testing.T) {
		fset, files := parse(`package x
func stranger(cmd types.ExecutedCommand) bool {
	switch o := cmd.Outcome; o {
	case "executed":
		return true
	}
	return false
}
`)
		problems := outcomeCensusCheck(outcomeSwitchesIn(fset, "x", files, members), nil, members)
		joined := strings.Join(problems, "\n")
		if !strings.Contains(joined, "x/probe.go:stranger is not registered") {
			t.Fatalf("problems = %v", problems)
		}
	})
	t.Run("tagless_switch_comparing_outcome_is_detected_with_literals", func(t *testing.T) {
		fset, files := parse(`package x
func total(cmd types.ExecutedCommand) bool {
	switch {
	case cmd.Outcome == "executed" && cmd.ExitCode == 0:
		return true
	case cmd.Outcome != types.ExecutedCommandOutcomeTimeout:
		return false
	}
	return false
}
`)
		problems := outcomeCensusCheck(outcomeSwitchesIn(fset, "x", files, members), []outcomeSwitchRegistration{{dir: "x", file: "probe.go", fn: "total"}}, members)
		joined := strings.Join(problems, "\n")
		if !strings.Contains(joined, `member ExecutedCommandOutcomeExecuted spelled as the literal "executed"`) {
			t.Fatalf("problems = %v", problems)
		}
	})
	t.Run("helper_call_tag_returning_outcome_is_detected", func(t *testing.T) {
		fset, files := parse(`package x
func outcomeOf(cmd types.ExecutedCommand) string { return cmd.Outcome }
func stranger(cmd types.ExecutedCommand) bool {
	switch outcomeOf(cmd) {
	case "executed":
		return true
	}
	return false
}
`)
		problems := outcomeCensusCheck(outcomeSwitchesIn(fset, "x", files, members), nil, members)
		joined := strings.Join(problems, "\n")
		if !strings.Contains(joined, "x/probe.go:stranger is not registered") {
			t.Fatalf("problems = %v", problems)
		}
	})
	t.Run("map_lookup_keyed_by_outcome_is_detected", func(t *testing.T) {
		fset, files := parse(`package x
var packageRank = map[string]int{"timeout": 2}
func local(cmd types.ExecutedCommand) int {
	rank := map[string]int{types.ExecutedCommandOutcomeExecuted: 1, "timeout": 2}
	return rank[cmd.Outcome]
}
func viaPackage(cmd types.ExecutedCommand) int { return packageRank[cmd.Outcome] }
func unresolvable(cmd types.ExecutedCommand, rank map[string]int) int { return rank[cmd.Outcome] }
`)
		reg := []outcomeSwitchRegistration{
			{dir: "x", file: "probe.go", fn: "local"},
			{dir: "x", file: "probe.go", fn: "viaPackage"},
			{dir: "x", file: "probe.go", fn: "unresolvable"},
		}
		problems := outcomeCensusCheck(outcomeSwitchesIn(fset, "x", files, members), reg, members)
		joined := strings.Join(problems, "\n")
		for _, want := range []string{
			`member ExecutedCommandOutcomeTimeout spelled as the literal "timeout"`,
			"map lookup keyed by ExecutedCommand.Outcome over a map the census cannot resolve",
			"does not enumerate the members ExecutedCommandOutcomeTimeout", // the local map lacks the member as a constant
		} {
			if !strings.Contains(joined, want) {
				t.Fatalf("self-red missed %q: %v", want, problems)
			}
		}
	})
	// Fold-in round six: the two-statement rename (`o := cmd.Outcome` and a
	// later `switch o` / `rank[o]`) is recognized by taint propagation
	// through local assignments, and plain if-chain equality comparisons of
	// `.Outcome` (or an Outcome-tainted local) against string literals are
	// detected anywhere in the tree — a member literal is red (constants
	// required) and, in the command domain, an out-of-set literal is red
	// too. `""` (the unset zero value) stays exempt.
	t.Run("two_statement_rename_switch_is_detected", func(t *testing.T) {
		fset, files := parse(`package x
func stranger(cmd types.ExecutedCommand) bool {
	o := cmd.Outcome
	switch o {
	case "executed":
		return true
	}
	return false
}
`)
		problems := outcomeCensusCheck(outcomeSwitchesIn(fset, "x", files, members), nil, members)
		if !strings.Contains(strings.Join(problems, "\n"), "x/probe.go:stranger is not registered") {
			t.Fatalf("problems = %v", problems)
		}
	})
	t.Run("two_statement_rename_map_lookup_is_detected", func(t *testing.T) {
		fset, files := parse(`package x
func stranger(cmd types.ExecutedCommand) int {
	o := cmd.Outcome
	rank := map[string]int{"timeout": 2}
	return rank[o]
}
`)
		problems := outcomeCensusCheck(outcomeSwitchesIn(fset, "x", files, members), nil, members)
		if !strings.Contains(strings.Join(problems, "\n"), "x/probe.go:stranger is not registered") {
			t.Fatalf("problems = %v", problems)
		}
	})
	t.Run("if_chain_member_literal_comparison_is_red", func(t *testing.T) {
		fset, files := parse(`package x
func compare(cmd types.ExecutedCommand) bool {
	if cmd.Outcome == "executed" {
		return true
	}
	return false
}
`)
		reg := []outcomeSwitchRegistration{{dir: "x", file: "probe.go", fn: "compare"}}
		problems := outcomeCensusCheck(outcomeSwitchesIn(fset, "x", files, members), reg, members)
		if !strings.Contains(strings.Join(problems, "\n"), `member ExecutedCommandOutcomeExecuted spelled as the literal "executed"`) {
			t.Fatalf("problems = %v", problems)
		}
	})
	t.Run("if_chain_tainted_local_out_of_set_literal_is_red", func(t *testing.T) {
		fset, files := parse(`package x
func compare(cmd types.ExecutedCommand) bool {
	o := cmd.Outcome
	if o != types.ExecutedCommandOutcomeExecuted && o == "wibble" {
		return true
	}
	return false
}
`)
		reg := []outcomeSwitchRegistration{{dir: "x", file: "probe.go", fn: "compare"}}
		problems := outcomeCensusCheck(outcomeSwitchesIn(fset, "x", files, members), reg, members)
		if !strings.Contains(strings.Join(problems, "\n"), `out-of-set literal "wibble"`) {
			t.Fatalf("problems = %v", problems)
		}
	})
	t.Run("empty_string_and_non_literal_comparisons_stay_green", func(t *testing.T) {
		fset, files := parse(`package x
func compare(cmd types.ExecutedCommand, label string) bool {
	return cmd.Outcome != "" && cmd.Outcome == label
}
`)
		if problems := outcomeCensusCheck(outcomeSwitchesIn(fset, "x", files, members), nil, members); len(problems) != 0 {
			t.Fatalf("problems = %v", problems)
		}
	})
	t.Run("diagnostic_domain_comparison_word_stays_green_member_literal_red", func(t *testing.T) {
		fset, files := parse(`package x
func looksPassed(diag types.VerificationDiagnostic) bool {
	if diag.Outcome == "passed" {
		return true
	}
	return diag.Outcome == "executed"
}
`)
		reg := []outcomeSwitchRegistration{{dir: "x", file: "probe.go", fn: "looksPassed", domain: outcomeDomainDiagnostic}}
		problems := outcomeCensusCheck(outcomeSwitchesIn(fset, "x", files, members), reg, members)
		joined := strings.Join(problems, "\n")
		if strings.Contains(joined, `"passed"`) || !strings.Contains(joined, `member ExecutedCommandOutcomeExecuted spelled as the literal "executed"`) {
			t.Fatalf("problems = %v", problems)
		}
	})

	t.Run("total_switch_naming_every_member_is_green", func(t *testing.T) {
		fset, files := parse(`package x
func total(cmd types.ExecutedCommand) bool {
	switch cmd.Outcome {
	case "", types.ExecutedCommandOutcomeExecuted:
		return true
	case types.ExecutedCommandOutcomeTimeout:
		return false
	default:
		return false
	}
}
func mixed(diag types.VerificationDiagnostic) bool { switch diag.Outcome { case "passed", types.ExecutedCommandOutcomeExecuted: return true }; return false }
`)
		if problems := outcomeCensusCheck(outcomeSwitchesIn(fset, "x", files, members), reg, members); len(problems) != 0 {
			t.Fatalf("problems = %v", problems)
		}
	})
}
