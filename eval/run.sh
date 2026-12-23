#!/usr/bin/env bash
#
# Multi-sample evaluation runner.
#
# Usage:
#   eval/run.sh <case-file> [N]
#   eval/run.sh eval/cases/df1.case 5
#
# Runs the case N times (default 3), captures stdout/log per run, checks
# EXPECT_CONTAINS / EXPECT_NOT_CONTAINS substrings, and optionally
# EXPECT_MATCHES_REGEX (ERE, ALL must match — useful for numeric
# scalar answers like "at least 4 digits somewhere in the answer"),
# EXPECT_PRIMARY_{CONTAINS,NOT_CONTAINS,MATCHES_REGEX,MATCHES_TEXT_REGEX}
# optionally scopes assertions to the render-time model-owned primary body,
# excluding system-owned blocks, mixed-ownership document caveats/role
# disclosures and citation/recovery appendices. The
# bound .answer-surfaces.json receipt is mandatory for these scoped oracles.
# EXPECT_SECTIONS (space-sep tokens, ALL must appear as literal
# substrings — useful for comparison questions that require both
# sides of "A vs B" to be mentioned), EXPECT_MATCHES_TEXT_REGEX
# (newline-separated ERE over whitespace-folded answer text, useful for
# rich multi-section answers where related signals may land on adjacent
# lines), optional EXPECT_PRINCIPAL_{CONTAINS,NOT_CONTAINS,
# MATCHES_REGEX,MATCHES_TEXT_REGEX} over model-owned blocks plus the document
# citation/snippet appendix (never recovery attachments), EXPECT_INVENTORY_ROWSETS plus
# typed row/count declarations; optional per-rowset
# EXPECT_INVENTORY_SECTION_LABEL_<ROWSET> names the preferred visible section;
# optional EXPECT_INVENTORY_ROW_MARKER_<ROWSET> is the stable group
# discriminator and scopes either a marker-bearing section or inline rows
# EXPECT_DYNAMIC_SCALARS plus per-ID command/data-scope/surface/binding fields
# recompute checkout-dependent scalar expectations and bind them to the chosen
# answer surface without hard-coding a repository count,
# EXPECT_OPERATION_TERMINAL_STATUS plus optional material coverage/ref fields
# validate the last system-authored operation evaluation event,
# for category-level inventory correctness, and EXPECT_LOG_MATCHES_REGEX /
# EXPECT_LOG_NOT_MATCHES_REGEX (newline-separated ERE patterns over
# the control-plane log, useful for hidden subsystem-execution guards).
# EXPECT_SUCCESSFUL_TOOL_RESULTS (space-separated tool names) requires a
# diagnostic ToolResult.Success=true header for each tool, not merely a call
# attempt. Legacy multiline logs are not tamper-proof receipts; this matcher
# does not replace actual result/publication oracles or manual audit.
# Extracts mechanism trace metrics from each run's debug log, and
# prints a markdown summary.
#
# Output layout:
#   eval/results/<case-id>-<timestamp>/
#     run-1.out          # codrax stdout
#     run-1.metrics.txt  # mechanism trace counters
#     run-1.verdict      # PASS/FAIL + reason
#     run-1.plan-1.json  # write mode: plan-step original (immutable archive)
#     run-1.plan-2.json  # write mode: post-apply live-plan mirror, when the
#                        # apply step changed the plan file (replans and/or
#                        # apply stamps; run-1.plan.json itself is the
#                        # engine-maintained live mirror of the last plan)
#     summary.md         # aggregated table
# Cases that require a native runtime may set REQUIRED_EXECUTABLES to a
# space-separated PATH command list. Missing prerequisites produce a typed
# SKIP result before any model call; they never count as product PASS/FAIL.

set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=eval/runner_lib.sh
source "$SCRIPT_DIR/runner_lib.sh"

# 2026-05-10 — honor sweep-private binary snapshot to avoid
# concurrent-rebuild races. parallel_all.sh sets CODRAX_BIN to a
# stable copy; standalone usage falls back to ./codrax.
CODRAX_BIN_FROM_ENV="${CODRAX_BIN:-}"
CODRAX_BIN="${CODRAX_BIN_FROM_ENV:-./codrax}"
# GAP-EVAL-W1 infra: write-mode steps cd into their per-run scratch, so a
# relative binary path (./codrax, ./.codrax-selected-*) must be absolutized
# once here (exit 127 otherwise). Resolved against the repo root the script
# computes below; kept lazy via a helper because ROOT is set later.
codrax_bin_abs() {
  if [[ "$CODRAX_BIN" == /* ]]; then
    printf '%s' "$CODRAX_BIN"
  else
    printf '%s/%s' "$ROOT" "${CODRAX_BIN#./}"
  fi
}
CODRAX_PROVIDER_ARGS_RAW_FROM_ENV="${CODRAX_PROVIDER_ARGS_RAW:-}"
# Operator input, captured before loading the case. Only the isolated
# single-shot apply lane carries this one JSON argument. No shell expansion.
readonly REVIEWED_COMMAND_FROM_OPERATOR="${CODRAX_EVAL_OBSERVE_COMMAND:-}"
unset CODRAX_EVAL_OBSERVE_COMMAND

# Write apply drives a controller loop (apply -> verify -> replan), so it needs
# room for several honest verification failures and repairs. Keep this below
# the production default (50) and separate from the 15-step read/plan budget;
# the larger budget never relaxes verification or turns a failed patch green.
WRITE_APPLY_PIPELINE_MAX_STEPS=24

if [[ $# -lt 1 ]]; then
  echo "usage: $0 <case-file> [N]" >&2
  exit 2
fi

CASE_FILE="$1"
N_CLI="${2:-}"

if [[ ! -f "$CASE_FILE" ]]; then
  echo "case file not found: $CASE_FILE" >&2
  exit 2
fi

# shellcheck source=/dev/null
source "$CASE_FILE"

# Run-count precedence: explicit CLI arg > case-declared N_DEFAULT > 3.
# N_DEFAULT (EVALGUARD 件4, 2026-07-19) lets an expensive case (large real
# traces, long windows) declare its own default without changing any caller:
# sweep scripts keep passing an explicit N and win unconditionally.
N="${N_CLI:-${N_DEFAULT:-3}}"

: "${ID:?case must define ID}"
: "${QUESTION:?case must define QUESTION}"
EXPECT_CONTAINS="${EXPECT_CONTAINS:-}"
EXPECT_NOT_CONTAINS="${EXPECT_NOT_CONTAINS:-}"
EXPECT_MATCHES_REGEX="${EXPECT_MATCHES_REGEX:-}"
EXPECT_MATCHES_TEXT_REGEX="${EXPECT_MATCHES_TEXT_REGEX:-}"
EXPECT_MERMAID_MIN_EDGES="${EXPECT_MERMAID_MIN_EDGES:-}"
EXPECT_MERMAID_MIN_INCIDENT_NODES="${EXPECT_MERMAID_MIN_INCIDENT_NODES:-}"
EXPECT_TYPED_DIAGRAM_PARTICIPANT_COVERAGE="${EXPECT_TYPED_DIAGRAM_PARTICIPANT_COVERAGE:-}"
EXPECT_PRINCIPAL_CONTAINS="${EXPECT_PRINCIPAL_CONTAINS:-}"
EXPECT_PRINCIPAL_NOT_CONTAINS="${EXPECT_PRINCIPAL_NOT_CONTAINS:-}"
EXPECT_PRINCIPAL_MATCHES_REGEX="${EXPECT_PRINCIPAL_MATCHES_REGEX:-}"
EXPECT_PRINCIPAL_MATCHES_TEXT_REGEX="${EXPECT_PRINCIPAL_MATCHES_TEXT_REGEX:-}"
EXPECT_PRIMARY_CONTAINS="${EXPECT_PRIMARY_CONTAINS:-}"
EXPECT_PRIMARY_NOT_CONTAINS="${EXPECT_PRIMARY_NOT_CONTAINS:-}"
EXPECT_PRIMARY_MATCHES_REGEX="${EXPECT_PRIMARY_MATCHES_REGEX:-}"
EXPECT_PRIMARY_MATCHES_TEXT_REGEX="${EXPECT_PRIMARY_MATCHES_TEXT_REGEX:-}"
EXPECT_SECTIONS="${EXPECT_SECTIONS:-}"
EXPECT_SUCCESSFUL_TOOL_RESULTS="${EXPECT_SUCCESSFUL_TOOL_RESULTS:-}"
EXPECT_DIMENSIONS="${EXPECT_DIMENSIONS:-}"
EXPECT_INVENTORY_ROWSETS="${EXPECT_INVENTORY_ROWSETS:-}"
EXPECT_DYNAMIC_SCALARS="${EXPECT_DYNAMIC_SCALARS:-}"
EXPECT_OPERATION_TERMINAL_STATUS="${EXPECT_OPERATION_TERMINAL_STATUS:-}"
EXPECT_OPERATION_MATERIAL_COVERAGE_STATUS="${EXPECT_OPERATION_MATERIAL_COVERAGE_STATUS:-}"
EXPECT_OPERATION_COVERAGE_REF_REGEX="${EXPECT_OPERATION_COVERAGE_REF_REGEX:-}"
EXPECT_OPERATION_COVERAGE_SOURCE_REGEX="${EXPECT_OPERATION_COVERAGE_SOURCE_REGEX:-}"
EXPECT_TRACE_FINAL_PROJECTION_BLOCKS="${EXPECT_TRACE_FINAL_PROJECTION_BLOCKS:-}"
# Runtime-artifact eval cases may attach inline text, a file or a log array:
# LOG=<inline panic> / LOG_FILE=<path> / LOG_FILES=(<paths...>) exercise
# --log-text / --log / repeated --log without concatenating physical sources.
# HTRACE=<inline trace> / HTRACE_FILE=<path> exercise --htrace-text / --htrace.
LOG="${LOG:-}"
LOG_FILE="${LOG_FILE:-}"
if ! declare -p LOG_FILES >/dev/null 2>&1; then
  LOG_FILES=()
elif [[ "$(declare -p LOG_FILES)" != "declare -a "* ]]; then
  echo "case LOG_FILES must be an indexed array of file paths" >&2
  exit 2
fi
HTRACE="${HTRACE:-}"
HTRACE_FILE="${HTRACE_FILE:-}"
HTRACE_STDIN_FILE="${HTRACE_STDIN_FILE:-}"
if [[ -n "$HTRACE_STDIN_FILE" && ( -n "$HTRACE" || -n "$HTRACE_FILE" || -n "$LOG" || -n "$LOG_FILE" || ${#LOG_FILES[@]} -gt 0 ) ]]; then
  echo "case HTRACE_STDIN_FILE must be the only attachment" >&2
  exit 2
fi
if [[ -n "$LOG" && -n "$LOG_FILE" ]]; then
  echo "case must not set both LOG and LOG_FILE" >&2
  exit 2
fi
if [[ ${#LOG_FILES[@]} -gt 0 && ( -n "$LOG" || -n "$LOG_FILE" ) ]]; then
  echo "case LOG_FILES must not be combined with LOG or LOG_FILE" >&2
  exit 2
fi
if [[ -n "$HTRACE" && -n "$HTRACE_FILE" ]]; then
  echo "case must not set both HTRACE and HTRACE_FILE" >&2
  exit 2
fi
if [[ ( -n "$LOG" || -n "$LOG_FILE" || ${#LOG_FILES[@]} -gt 0 ) && ( -n "$HTRACE" || -n "$HTRACE_FILE" ) ]]; then
  echo "case must not set log and htrace attachments together" >&2
  exit 2
fi
# Write-mode eval vars (session 35). MODE=plan|apply switches the
# runner from the default read-mode dispatch to the write pipeline
# through the current CLI contract: --mode=write --write-phase=<phase>;
# FIXTURE points at a source tree under eval/fixtures/ that gets
# cloned into a scratch git repo per-run. PLAN_EXPECT_REGEX runs
# against the emitted ChangePlan JSON (always checked when MODE is
# non-empty). POST_APPLY_FILE scopes the EXPECT_* verdict checks to
# a single file's post-apply content for MODE=apply. POST_APPLY_FILES is an
# explicit newline-separated list of literal relative paths: every target
# must independently satisfy the same EXPECT_* checks. The two declarations
# are mutually exclusive. When neither is set, the legacy verdict still reads
# the concatenation of all tracked fixture files.
# MODE=apply also writes run-N.write-apply.json and, by default,
# requires both an authoritative current-plan post_apply_verify ChangeReport
# with passed=true and the same plan's typed final workflow verdict=verified.
# Set COMMANDLESS_APPLY=1 to exercise the user-facing
# single-shot Auto Pilot path (`--mode=write --request ...`) instead of
# the historical plan-file import path. Set ALLOW_UNVERIFIED_APPLY=1 only
# for explicit harness smoke cases that are not expected to reach verification.
MODE="${MODE:-}"
FIXTURE="${FIXTURE:-}"
PLAN_EXPECT_REGEX="${PLAN_EXPECT_REGEX:-}"
POST_APPLY_FILE="${POST_APPLY_FILE:-}"
POST_APPLY_FILES="${POST_APPLY_FILES:-}"
POST_APPLY_SCOPE_FILES=()
if [[ -n "$POST_APPLY_FILES" ]]; then
  if [[ -n "$POST_APPLY_FILE" ]]; then
    echo "case must not set both POST_APPLY_FILE and POST_APPLY_FILES" >&2
    exit 2
  fi
  if [[ "$MODE" != "apply" ]]; then
    echo "case POST_APPLY_FILES requires MODE=apply" >&2
    exit 2
  fi
  while IFS= read -r scope_path || [[ -n "$scope_path" ]]; do
    [[ -n "$scope_path" ]] || continue
    if ! eval_post_apply_scope_path_valid "$scope_path"; then
      printf 'invalid POST_APPLY_FILES path: %q\n' "$scope_path" >&2
      exit 2
    fi
    POST_APPLY_SCOPE_FILES+=("$scope_path")
  done <<<"$POST_APPLY_FILES"
  if (( ${#POST_APPLY_SCOPE_FILES[@]} == 0 )); then
    echo "case POST_APPLY_FILES must contain at least one path" >&2
    exit 2
  fi
fi
COMMANDLESS_APPLY="${COMMANDLESS_APPLY:-}"
ALLOW_UNVERIFIED_APPLY="${ALLOW_UNVERIFIED_APPLY:-}"
REQUIRED_EXECUTABLES="${REQUIRED_EXECUTABLES:-}"
# Read evals are expected to reach the validated answer carrier. Cases whose
# explicit subject is the degraded fallback lane may opt out, but ordinary
# answer regexes must not turn SkipAnswerChecks=true into a false green.
ALLOW_DEGRADED_READ_ANSWER="${ALLOW_DEGRADED_READ_ANSWER:-}"
# Multi-repo eval (2026-05-08): when MULTIREPO=<seed-name> is set, the
# runner copies eval/fixtures/<seed-name>/ to a scratch parent dir and
# `git init`-s each immediate child sub-repo (no .git/ checked into the
# codrax repo itself). codrax is then dispatched with --repo <scratch>
# so the topology layer (LoadOrDiscover BFS depth=4) auto-detects the
# sub-repos. Write-mode multi-repo cases must additionally set
# MULTIREPO_WRITE_ROOT=<child-root-rel>; the product then scopes the write run
# to exactly that active sub-repo while still receiving the parent topology.
MULTIREPO="${MULTIREPO:-}"
MULTIREPO_WRITE_ROOT="${MULTIREPO_WRITE_ROOT:-}"
# FOCUS is the comma-separated --focus value forwarded to the binary
# when MULTIREPO is set. Each token is a slug-or-RootRel resolved by
# topology.Resolve. Empty (default) = no pin, the routing fold's A
# channel is empty. Used by mr_pin_isolation / future cases that test
# operator pin behaviour without REPL interaction.
FOCUS="${FOCUS:-}"
# CAP overrides multi_repo_max_active for the eval-specific yaml
# (multirepo_settings.yaml). Empty (default) keeps the file's own
# value; setting CAP="2" makes one of the 3 multirepo-basic sub-repos
# fall outside the active set so mr_inactive_path can test the L1
# refusal + L0 advisory recovery path.
CAP="${CAP:-}"
# Optional read-mode settings override for one eval case. This is intentionally
# single-repo/read-only so normal read cases keep the operator's environment
# unchanged and write/multirepo fixtures continue to use their dedicated yaml.
SETTINGS="${SETTINGS:-}"
DATA_FIXTURE="${DATA_FIXTURE:-}"
# Optional sanity floor for cases whose correct final answer is intentionally
# very short, such as strict scalar/data-only outputs. Keep the default floor
# for ordinary explanatory answers; individual cases may lower it when their
# output contract explicitly requires a tiny payload.
MIN_OUTPUT_CHARS="${MIN_OUTPUT_CHARS:-20}"

# Eval efficiency telemetry is deliberately metrics-based and does not affect
# product routing. Defaults surface commercially rough convergence in the
# markdown summary; MAX_* knobs are opt-in hard budgets for focused eval cases.
ADVISORY_MAX_WALL_SECONDS="${ADVISORY_MAX_WALL_SECONDS:-180}"
ADVISORY_MAX_EXPLORER_ITERS="${ADVISORY_MAX_EXPLORER_ITERS:-12}"
ADVISORY_MAX_MIDLOOP_INJECT="${ADVISORY_MAX_MIDLOOP_INJECT:-4}"
ADVISORY_MAX_TOOL_READ_FILE="${ADVISORY_MAX_TOOL_READ_FILE:-8}"
ADVISORY_MAX_TOOL_LIST_FILES="${ADVISORY_MAX_TOOL_LIST_FILES:-4}"
ADVISORY_MAX_CONTEXT_TOKENS_EST="${ADVISORY_MAX_CONTEXT_TOKENS_EST:-60000}"
ADVISORY_MAX_CONTEXT_WINDOW_PCT="${ADVISORY_MAX_CONTEXT_WINDOW_PCT:-30}"
ADVISORY_MAX_TRANSIENT_RETRY_CHECKPOINTS="${ADVISORY_MAX_TRANSIENT_RETRY_CHECKPOINTS:-0}"
ADVISORY_MAX_MERMAID_SOURCE_REPAIR_APPLIED="${ADVISORY_MAX_MERMAID_SOURCE_REPAIR_APPLIED:-0}"
ADVISORY_MAX_TOOL_HISTORY_PRUNES="${ADVISORY_MAX_TOOL_HISTORY_PRUNES:-0}"
ADVISORY_MAX_UNAVAILABLE_TOOL_ATTEMPTS="${ADVISORY_MAX_UNAVAILABLE_TOOL_ATTEMPTS:-0}"
ADVISORY_MAX_ANSWER_CONTRACT_ADVISORIES="${ADVISORY_MAX_ANSWER_CONTRACT_ADVISORIES:-0}"
ADVISORY_MAX_FINALIZER_REJECTS="${ADVISORY_MAX_FINALIZER_REJECTS:-1}"
ADVISORY_MAX_INVESTIGATION_COMPLETE_REJECTS="${ADVISORY_MAX_INVESTIGATION_COMPLETE_REJECTS:-1}"
ADVISORY_MAX_PIPELINE_DISPATCHES="${ADVISORY_MAX_PIPELINE_DISPATCHES:-8}"
MAX_WALL_SECONDS="${MAX_WALL_SECONDS:-}"
MAX_EXPLORER_ITERS="${MAX_EXPLORER_ITERS:-}"
MAX_MIDLOOP_INJECT="${MAX_MIDLOOP_INJECT:-}"
MAX_TOOL_READ_FILE="${MAX_TOOL_READ_FILE:-}"
MAX_TOOL_LIST_FILES="${MAX_TOOL_LIST_FILES:-}"
MAX_CONTEXT_TOKENS_EST="${MAX_CONTEXT_TOKENS_EST:-}"
MAX_CONTEXT_WINDOW_PCT="${MAX_CONTEXT_WINDOW_PCT:-}"
MAX_TRANSIENT_RETRY_CHECKPOINTS="${MAX_TRANSIENT_RETRY_CHECKPOINTS:-}"
MAX_MERMAID_SOURCE_REPAIR_APPLIED="${MAX_MERMAID_SOURCE_REPAIR_APPLIED:-}"
MAX_TOOL_HISTORY_PRUNES="${MAX_TOOL_HISTORY_PRUNES:-}"
MAX_UNAVAILABLE_TOOL_ATTEMPTS="${MAX_UNAVAILABLE_TOOL_ATTEMPTS:-}"
MAX_ANSWER_CONTRACT_ADVISORIES="${MAX_ANSWER_CONTRACT_ADVISORIES:-}"
MAX_FINALIZER_REJECTS="${MAX_FINALIZER_REJECTS:-}"
MAX_INVESTIGATION_COMPLETE_REJECTS="${MAX_INVESTIGATION_COMPLETE_REJECTS:-}"
MAX_PIPELINE_DISPATCHES="${MAX_PIPELINE_DISPATCHES:-}"

case "$MODE" in
  "" | read | plan | apply) ;;
  *)
    echo "case MODE=$MODE invalid (allowed: plan, apply, or empty for read)" >&2
    exit 2
    ;;
esac
if [[ -n "$MODE" && "$MODE" != "read" && -z "$FIXTURE" && -z "$MULTIREPO" ]]; then
  echo "case MODE=$MODE requires FIXTURE=<path under eval/fixtures> or MULTIREPO=<seed-name> with MULTIREPO_WRITE_ROOT" >&2
  exit 2
fi
if [[ -n "$FIXTURE" && ! -d "$FIXTURE" ]]; then
  # Resolve after we cd into $ROOT below; defer the dir-exists check.
  :
fi
if [[ -n "$MULTIREPO" && -n "$MODE" && "$MODE" != "read" ]]; then
  if [[ -z "$MULTIREPO_WRITE_ROOT" ]]; then
    echo "case MULTIREPO=$MULTIREPO MODE=$MODE requires MULTIREPO_WRITE_ROOT=<child-root-rel>" >&2
    exit 2
  fi
fi
if [[ -n "$MULTIREPO" && -n "$FIXTURE" ]]; then
  echo "case MULTIREPO=$MULTIREPO and FIXTURE=$FIXTURE are mutually exclusive" >&2
  exit 2
fi
if [[ -n "$MULTIREPO_WRITE_ROOT" && ( -z "$MULTIREPO" || -z "$MODE" || "$MODE" == "read" ) ]]; then
  echo "case MULTIREPO_WRITE_ROOT=$MULTIREPO_WRITE_ROOT requires MULTIREPO and MODE=plan|apply" >&2
  exit 2
fi
if [[ -n "$SETTINGS" && -n "$MODE" && "$MODE" != "read" ]]; then
  echo "case SETTINGS=$SETTINGS is read-mode only and is incompatible with MODE=$MODE" >&2
  exit 2
fi
if [[ -n "$SETTINGS" && -n "$MULTIREPO" ]]; then
  echo "case SETTINGS=$SETTINGS is incompatible with MULTIREPO=$MULTIREPO; use the multirepo settings fixture instead" >&2
  exit 2
fi
if [[ -n "$DATA_FIXTURE" && ( -n "$MULTIREPO" || ( -n "$MODE" && "$MODE" != "read" ) ) ]]; then
  echo "case DATA_FIXTURE=$DATA_FIXTURE is read-mode only and is incompatible with MULTIREPO or write MODE" >&2
  exit 2
fi

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
if [[ -n "$MULTIREPO_WRITE_ROOT" && -z "$FOCUS" ]]; then
  FOCUS="$MULTIREPO_WRITE_ROOT"
fi
CODRAX_PROVIDER_ARGS=()
if [[ -n "$CODRAX_PROVIDER_ARGS_RAW_FROM_ENV" ]]; then
  # Env vars cannot carry bash arrays across the convergence_audit -> run.sh
  # process boundary. This string form is for simple flag/value pairs such as
  # `--providers /path/to/providers.yaml`; array callers keep working.
  read -r -a CODRAX_PROVIDER_ARGS <<<"$CODRAX_PROVIDER_ARGS_RAW_FROM_ENV"
elif [[ -f "$ROOT/providers.yaml" ]]; then
  CODRAX_PROVIDER_ARGS=(--providers "$ROOT/providers.yaml")
fi
if [[ -n "$SETTINGS" && ! -f "$SETTINGS" ]]; then
  echo "case SETTINGS file not found: $SETTINGS" >&2
  exit 2
fi
if [[ -n "$LOG_FILE" && ! -f "$LOG_FILE" ]]; then
  echo "case LOG_FILE not found: $LOG_FILE" >&2
  exit 2
fi
for log_file in ${LOG_FILES[@]+"${LOG_FILES[@]}"}; do
  if [[ -z "$log_file" || ! -f "$log_file" ]]; then
    echo "case LOG_FILES member not found: $log_file" >&2
    exit 2
  fi
done
if [[ -n "$HTRACE_FILE" && ! -f "$HTRACE_FILE" ]]; then
  echo "case HTRACE_FILE not found: $HTRACE_FILE" >&2
  exit 2
fi
if [[ -n "$HTRACE_STDIN_FILE" && ! -f "$HTRACE_STDIN_FILE" ]]; then
  echo "case HTRACE_STDIN_FILE not found: $HTRACE_STDIN_FILE" >&2
  exit 2
fi

TS="$(date +%Y%m%d-%H%M%S)"
RESULTS_ROOT="${EVAL_RESULTS_ROOT:-eval/results}"
OUTDIR="${RESULTS_ROOT}/${ID}-${TS}"
mkdir -p "$RESULTS_ROOT"
# OUTDIR must be EXCLUSIVE to this invocation: two run.sh processes started
# for the SAME case in the SAME second used to share ID-TS and silently race
# each other's run-1.out / scratch / verdict bytes (witnessed 2026-07-14:
# parallel same-case arms cross-contaminated verdicts; concurrent
# setup_scratch on the shared path produced setup_fail). Plain mkdir is the
# atomic claim; on collision take the next .N suffix (eval_latest_result_dir
# tolerates it: prefix strip + string compare + mtime sort).
outdir_claim=2
while ! mkdir "$OUTDIR" 2>/dev/null; do
  OUTDIR="${RESULTS_ROOT}/${ID}-${TS}.${outdir_claim}"
  outdir_claim=$((outdir_claim + 1))
  if [[ "$outdir_claim" -gt 64 ]]; then
    echo "cannot claim exclusive results dir under ${RESULTS_ROOT}/${ID}-${TS}" >&2
    exit 1
  fi
done

required_missing="$(eval_missing_required_executables "$REQUIRED_EXECUTABLES")"
required_status=$?
if [[ "$required_status" -ne 0 ]]; then
  echo "case REQUIRED_EXECUTABLES declaration invalid: $required_missing" >&2
  exit 2
fi
if [[ -n "$required_missing" ]]; then
  skip_reason="runtime_prerequisite_missing:${required_missing}"
  printf 'SKIP %s\n' "$skip_reason" >"$OUTDIR/run-1.verdict"
  printf '0\n' >"$OUTDIR/run-1.wall"
  printf 'Skipped before model dispatch: %s\n' "$skip_reason" >"$OUTDIR/run-1.out"
  {
    echo "exit_code=0"
    echo "runtime_prerequisite_status=unavailable"
    echo "runtime_prerequisite_missing=$required_missing"
    echo "analyzer_dispatches=0"
    echo "explorer_dispatches=0"
    echo "extractor_dispatches=0"
    echo "finalizer_dispatches=0"
  } >"$OUTDIR/run-1.metrics.txt"
  {
    echo "# Eval summary"
    echo
    echo "- case: $ID"
    echo "- verdict: SKIP"
    echo "- reason: $skip_reason"
  } >"$OUTDIR/summary.md"
  echo "case $ID skipped before model dispatch: $skip_reason" >&2
  exit 0
fi

# Standalone eval runs rebuild so metrics never silently use a stale
# binary. Parallel sweeps pass CODRAX_BIN as a private snapshot; in
# that mode rebuilding per case defeats the snapshot and dirties the
# working tree under concurrent runs.
if [[ -n "$CODRAX_BIN_FROM_ENV" && ! -x "$CODRAX_BIN" ]]; then
  echo "codrax snapshot missing or not executable: $CODRAX_BIN; falling back to ./codrax" >&2
  CODRAX_BIN_FROM_ENV=""
  CODRAX_BIN="./codrax"
fi
if [[ -n "$CODRAX_BIN_FROM_ENV" && -x "$CODRAX_BIN" ]]; then
  echo "using codrax snapshot: $CODRAX_BIN" >&2
else
  echo "building codrax..." >&2
  make build >/dev/null || { echo "build failed" >&2; exit 1; }
  CODRAX_BIN="./codrax"
fi

# ARTIFACT-KEEP (PIN-1 B7): runs write dumps into <root>/.codrax/output and
# the product's retention prune evicts the oldest — archive every existing
# witness/replay artifact BEFORE the first run so a sweep can never destroy
# the only copy (append-only .codrax/output_archive/, see runner_lib.sh).
eval_archive_output_artifacts "$ROOT"

echo "case: $ID  ($NAME)" >&2
echo "question: $QUESTION" >&2
echo "runs: $N" >&2
echo "outdir: $OUTDIR" >&2
echo >&2

count_pattern() {
  # Robust grep -c that returns "0" cleanly on no-match (grep exits 1).
  local pat="$1" file="$2" n
  if [[ -z "$file" || ! -f "$file" ]]; then
    echo 0
    return
  fi
  # Treat metric patterns as ERE. Several existing counters use alternation
  # and character classes; ERE keeps the run summary aligned with the
  # parallel-sweep helper in eval/runner_lib.sh.
  n=$(LC_ALL=C grep -aE -c "$pat" "$file" 2>/dev/null) || n=0
  echo "${n:-0}"
}

eval_count_completion_lane_fired() {
  local file="$1"
  # Count the typed mid-loop completion-ready family only when it actually
  # takes an action. Older eval summaries counted a prompt fragment, which
  # missed the production signal and made completion readiness look absent.
  count_pattern 'phase=midloop_signal .*key="explorer\.mid-loop\.completion-ready[^"]*".*→[[:space:]]*(inject_hint|stop)' "$file"
}

# scope_stdout <out-file> → prints ANSI-stripped, post-'━━━'-only body.
# Read-mode only: cmd/root.go prints the separator on stderr between
# thinking trace and final answer. Write-mode outputs (plan.json,
# post-apply files) are raw bytes and MUST NOT be scoped this way.
scope_stdout() {
  local out="$1" cleaned
  # The progress stream can contain multilingual text plus UI-truncated
  # previews. A preview may cut through a UTF-8 code point before adding
  # an ellipsis, which makes locale-aware sed/grep abort with
  # "illegal byte sequence" on macOS. Eval matching is byte-substring
  # matching, so force byte mode end-to-end here.
  cleaned="$(LC_ALL=C sed -r 's/\x1B\[[0-9;]*[A-Za-z]//g' "$out")"
  if LC_ALL=C grep -aqF '━━━' <<<"$cleaned"; then
    cleaned="$(LC_ALL=C awk 'found{print; next} /━━━/{found=1}' <<<"$cleaned")"
  fi
  printf '%s' "$cleaned"
}

# Scoped answer oracles consume final render ownership, not a list of headings.
# Full-answer oracles retain their historical stdout surface.

json_string_field() {
  local file="$1" field="$2"
  eval_json_top_string_field "$file" "$field"
}

json_number_field() {
  local file="$1" field="$2"
  [[ -f "$file" ]] || return 1
  LC_ALL=C sed -nE 's/^[[:space:]]*"'"$field"'"[[:space:]]*:[[:space:]]*([0-9]+).*/\1/p' "$file" | head -1
}

data_terminal_action_failed_count() {
  local file="$1"
  eval_data_terminal_action_failed_count "$file"
}

data_terminal_answer_len() {
  local summary="$1"
  LC_ALL=C sed -nE 's/.*answer_len=([0-9]+).*/\1/p' <<<"$summary" | head -1
}

latest_data_terminal_path() {
  local log="$1" path=""
  [[ -n "$log" && -f "$log" ]] || return 1
  path="$(LC_ALL=C sed -nE 's/.*\[cli\/data\] terminal full path=([^[:space:]]+).*/\1/p' "$log" | tail -1)"
  [[ -n "$path" ]] || return 1
  if [[ "$path" = /* ]]; then
    printf '%s' "$path"
  else
    printf '%s/%s' "$ROOT" "$path"
  fi
}

# setup_scratch <scratch-dir> — copies $ROOT/$FIXTURE into scratch and
# initialises it as a git repo with a single seed commit (write mode
# requires a git worktree). Wipes any prior contents. Uses a detached
# committer identity so no global git config is needed on CI hosts.
setup_scratch() {
  local scratch="$1"
  rm -rf "$scratch"
  mkdir -p "$scratch"
  cp -r "$ROOT/$FIXTURE/." "$scratch/"
  (
    cd "$scratch"
    git init -q -b main
    git -c user.email=eval@codrax -c user.name=eval add -A
    git -c user.email=eval@codrax -c user.name=eval commit -q -m "seed"
  ) || return $?
}

# setup_multirepo_scratch <scratch-parent-dir> — copies the seed under
# eval/fixtures/$MULTIREPO/ to <scratch-parent>, then git-init's every
# immediate subdirectory as its own sub-repo (the parent itself stays
# a plain dir, no .git/ — that is exactly what the topology BFS layer
# expects). README.md / shared assets at the parent level are NOT
# committed (they would not belong to any sub-repo). Each sub-repo
# gets a single seed commit so cgit-friendly tooling treats it as a
# real repo.
setup_multirepo_scratch() {
  local scratch="$1"
  rm -rf "$scratch"
  mkdir -p "$scratch"
  cp -r "$ROOT/eval/fixtures/$MULTIREPO/." "$scratch/"
  # Init each immediate subdir of $scratch as its own repo.
  local sub
  for sub in "$scratch"/*/; do
    [[ -d "$sub" ]] || continue
    (
      cd "$sub"
      git init -q -b main
      git -c user.email=eval@codrax -c user.name=eval add -A
      git -c user.email=eval@codrax -c user.name=eval commit -q -m "seed" 2>/dev/null || true
    ) || return $?
  done
}

# setup_data_scratch <scratch-dir> — copies eval/fixtures/<seed-name>/ to a
# scratch read-mode repo root for data-lane evals. It intentionally does not
# create source files or git history; the data lane should not require either.
setup_data_scratch() {
  local scratch="$1"
  rm -rf "$scratch"
  mkdir -p "$scratch"
  cp -r "$ROOT/eval/fixtures/$DATA_FIXTURE/." "$scratch/"
}

# run_read_step / run_plan_step / run_apply_step — the three pipeline
# invocations. All accept (run-i, out-file, log-dir) as positional args
# plus any mode-specific extras. Each appends to $out (read mode uses
# '>' to truncate on first call; write-mode apply appends after plan).
run_read_step() {
  if [[ -n "$HTRACE_STDIN_FILE" ]]; then
    # Reopen the full input once per run, without shell variables/base64 or
    # preview truncation. The child CLI owns its stdin and EOF boundary.
    ( HTRACE_FILE="-" HTRACE_STDIN_FILE="" run_read_step "$@" <"$HTRACE_STDIN_FILE" )
    return $?
  fi
  local i="$1" out="$2" logdir="$3"
  # Multi-repo eval (2026-05-08): when $4 is set, --repo points at the
  # multi-repo parent scratch (where each immediate child is its own
  # git repo), exercising the topology BFS + MultiGraph carrier.
  # Empty $4 falls back to the historical --repo . (codrax self-repo)
  # so all existing single-repo cases stay byte-identical.
  local repo_arg="."
  if [[ -n "${4:-}" ]]; then
    repo_arg="${4}"
  fi
  # FOCUS env (multi-repo only): forwarded as --focus per token.
  # Single-repo / no-MULTIREPO cases ignore FOCUS — the binary's
  # topology has no sub-repo to match the value, so the flag is a
  # no-op. Building the args dynamically keeps single-repo runs
  # byte-identical (no extra flag passed).
  local attach_args=()
  if [[ -n "$LOG" ]]; then
    attach_args=(--log-text "$LOG")
  elif [[ -n "$LOG_FILE" ]]; then
    attach_args=(--log "$LOG_FILE")
  elif [[ ${#LOG_FILES[@]} -gt 0 ]]; then
    local log_file
    for log_file in "${LOG_FILES[@]}"; do
      attach_args+=(--log "$log_file")
    done
  elif [[ -n "$HTRACE" ]]; then
    attach_args=(--htrace-text "$HTRACE")
  elif [[ -n "$HTRACE_FILE" ]]; then
    attach_args=(--htrace "$HTRACE_FILE")
  fi
  if [[ ${#attach_args[@]} -gt 0 ]]; then
    if [[ -n "$FOCUS" ]]; then
      "$CODRAX_BIN" ${CODRAX_PROVIDER_ARGS[@]+"${CODRAX_PROVIDER_ARGS[@]}"} --repo "$repo_arg" --branch main --pipeline-max-steps 15 \
        --log-level debug \
        --log-dir "$logdir" \
        "${attach_args[@]}" \
        --focus "$FOCUS" \
        --request "$QUESTION" \
        >"$out" 2>&1
    else
      "$CODRAX_BIN" ${CODRAX_PROVIDER_ARGS[@]+"${CODRAX_PROVIDER_ARGS[@]}"} --repo "$repo_arg" --branch main --pipeline-max-steps 15 \
        --log-level debug \
        --log-dir "$logdir" \
        "${attach_args[@]}" \
        --request "$QUESTION" \
        >"$out" 2>&1
    fi
  else
    if [[ -n "$FOCUS" ]]; then
      "$CODRAX_BIN" ${CODRAX_PROVIDER_ARGS[@]+"${CODRAX_PROVIDER_ARGS[@]}"} --repo "$repo_arg" --branch main --pipeline-max-steps 15 \
        --log-level debug \
        --log-dir "$logdir" \
        --focus "$FOCUS" \
        --request "$QUESTION" \
        >"$out" 2>&1
    else
      "$CODRAX_BIN" ${CODRAX_PROVIDER_ARGS[@]+"${CODRAX_PROVIDER_ARGS[@]}"} --repo "$repo_arg" --branch main --pipeline-max-steps 15 \
        --log-level debug \
        --log-dir "$logdir" \
        --request "$QUESTION" \
        >"$out" 2>&1
    fi
  fi
}

# GAP-EVAL-W1 eval-infra half (audit 2026-07-26): every WRITE-mode lane runs
# codrax with CWD = its own scratch, so the CWD-anchored runtime state
# (<CWD>/.codrax — workflow store, plans, logs default root) is PER-RUN and
# parallel write cases can never see each other's active runs. The
# commandless lane below already did this; plan/apply used to run from $ROOT
# and shared one store across every parallel case. Read lanes stay at $ROOT
# byte-identically (--repo "." semantics; read mode never touches the
# workflow store).
run_plan_step() {
  local i="$1" out="$2" logdir="$3" scratch="$4" plan="$5"
  local out_abs="$out" logdir_abs plan_abs="$plan" scratch_abs
  if [[ "$out_abs" != /* ]]; then
    out_abs="$ROOT/$out_abs"
  fi
  if [[ "$plan_abs" != /* ]]; then
    plan_abs="$ROOT/$plan_abs"
  fi
  logdir_abs="$(cd "$logdir" && pwd)"
  scratch_abs="$(cd "$scratch" && pwd)"
  echo "=== plan step (run $i) ===" >"$out_abs"
  if [[ -n "$FOCUS" ]]; then
    (
      cd "$scratch_abs" &&
        "$(codrax_bin_abs)" ${CODRAX_PROVIDER_ARGS[@]+"${CODRAX_PROVIDER_ARGS[@]}"} --repo "$scratch_abs" --branch main --pipeline-max-steps 15 \
          --mode=write --write-phase=plan --plan-out "$plan_abs" \
          --log-level debug \
          --log-dir "$logdir_abs" \
          --focus "$FOCUS" \
          --request "$QUESTION"
    ) >>"$out_abs" 2>&1
  else
    (
      cd "$scratch_abs" &&
        "$(codrax_bin_abs)" ${CODRAX_PROVIDER_ARGS[@]+"${CODRAX_PROVIDER_ARGS[@]}"} --repo "$scratch_abs" --branch main --pipeline-max-steps 15 \
          --mode=write --write-phase=plan --plan-out "$plan_abs" \
          --log-level debug \
          --log-dir "$logdir_abs" \
          --request "$QUESTION"
    ) >>"$out_abs" 2>&1
  fi
}

run_apply_step() {
  local i="$1" out="$2" logdir="$3" scratch="$4" plan="$5"
  local out_abs="$out" logdir_abs plan_abs="$plan" scratch_abs
  if [[ "$out_abs" != /* ]]; then
    out_abs="$ROOT/$out_abs"
  fi
  if [[ "$plan_abs" != /* ]]; then
    plan_abs="$ROOT/$plan_abs"
  fi
  logdir_abs="$(cd "$logdir" && pwd)"
  scratch_abs="$(cd "$scratch" && pwd)"
  echo "" >>"$out_abs"
  echo "=== apply step (run $i) ===" >>"$out_abs"
  if [[ -n "$FOCUS" ]]; then
    (
      cd "$scratch_abs" &&
        "$(codrax_bin_abs)" ${CODRAX_PROVIDER_ARGS[@]+"${CODRAX_PROVIDER_ARGS[@]}"} --repo "$scratch_abs" --branch main --pipeline-max-steps "$WRITE_APPLY_PIPELINE_MAX_STEPS" \
          --mode=write --write-phase=apply --plan-file "$plan_abs" --auto-apply \
          --log-level debug \
          --log-dir "$logdir_abs" \
          --focus "$FOCUS" \
          --request "$QUESTION"
    ) >>"$out_abs" 2>&1
  else
    (
      cd "$scratch_abs" &&
        "$(codrax_bin_abs)" ${CODRAX_PROVIDER_ARGS[@]+"${CODRAX_PROVIDER_ARGS[@]}"} --repo "$scratch_abs" --branch main --pipeline-max-steps "$WRITE_APPLY_PIPELINE_MAX_STEPS" \
          --mode=write --write-phase=apply --plan-file "$plan_abs" --auto-apply \
          --log-level debug \
          --log-dir "$logdir_abs" \
          --request "$QUESTION"
    ) >>"$out_abs" 2>&1
  fi
}

run_commandless_apply_step() {
  local i="$1" out="$2" logdir="$3" scratch="$4"
  local -a observation_args=()
  if [[ -n "$REVIEWED_COMMAND_FROM_OPERATOR" ]]; then
    observation_args=(--observe-command "$REVIEWED_COMMAND_FROM_OPERATOR")
  fi
  local out_abs="$out" logdir_abs scratch_abs
  if [[ "$out_abs" != /* ]]; then
    out_abs="$ROOT/$out_abs"
  fi
  logdir_abs="$(cd "$logdir" && pwd)"
  scratch_abs="$(cd "$scratch" && pwd)"
  echo "=== commandless apply step (run $i) ===" >"$out_abs"
  if [[ -n "$FOCUS" ]]; then
    (
      cd "$scratch_abs" &&
        "$(codrax_bin_abs)" ${CODRAX_PROVIDER_ARGS[@]+"${CODRAX_PROVIDER_ARGS[@]}"} --repo "$scratch_abs" --branch main --pipeline-max-steps "$WRITE_APPLY_PIPELINE_MAX_STEPS" \
          --mode=write \
          ${observation_args[@]+"${observation_args[@]}"} \
          --log-level debug \
          --log-dir "$logdir_abs" \
          --focus "$FOCUS" \
          --request "$QUESTION"
    ) >>"$out_abs" 2>&1
  else
    (
      cd "$scratch_abs" &&
        "$(codrax_bin_abs)" ${CODRAX_PROVIDER_ARGS[@]+"${CODRAX_PROVIDER_ARGS[@]}"} --repo "$scratch_abs" --branch main --pipeline-max-steps "$WRITE_APPLY_PIPELINE_MAX_STEPS" \
          --mode=write \
          ${observation_args[@]+"${observation_args[@]}"} \
          --log-level debug \
          --log-dir "$logdir_abs" \
          --request "$QUESTION"
    ) >>"$out_abs" 2>&1
  fi
}

# write_metrics <run-i> <exit-code> <log-file> — writes the mechanism
# trace counter file. Read-mode focused; write-mode cases see zeroes
# for analyzer/explorer counters (expected — write stages don't emit
# those log lines).
write_metrics() {
  local i="$1" rc="$2" log="$3" out_file="${4:-}"
  local metrics="$OUTDIR/run-$i.metrics.txt"
  local data_terminal_path="" data_terminal_status="" data_rounds="0" data_repair_rounds="0" data_record_count="0" data_result_summary="" data_answer_len="0" data_action_failed="0"
  local runtime_attachment_kind="none" log_triage_dispatches="0" perf_triage_dispatches="0" emit_log_triage_calls="0" emit_perf_trace_calls="0" runtime_prestage_dispatches="0"
  if [[ -n "$LOG" || -n "$LOG_FILE" || ${#LOG_FILES[@]} -gt 0 ]]; then
    runtime_attachment_kind="log"
  elif [[ -n "$HTRACE" || -n "$HTRACE_FILE" || -n "$HTRACE_STDIN_FILE" ]]; then
    runtime_attachment_kind="trace"
  fi
  log_triage_dispatches="$(eval_count_stage_dispatches "$log" log_triage)"
  perf_triage_dispatches="$(eval_count_stage_dispatches "$log" perf_triage)"
  emit_log_triage_calls="$(eval_count_tool_calls "$log" emit_log_triage)"
  emit_perf_trace_calls="$(eval_count_tool_calls "$log" emit_perf_trace)"
  runtime_prestage_dispatches=$(( ${log_triage_dispatches:-0} + ${perf_triage_dispatches:-0} ))
  data_terminal_path="$(latest_data_terminal_path "$log" 2>/dev/null || true)"
  if [[ -n "$data_terminal_path" && -f "$data_terminal_path" ]]; then
    data_terminal_status="$(json_string_field "$data_terminal_path" "status" || true)"
    data_rounds="$(json_number_field "$data_terminal_path" "data_rounds" || true)"
    data_repair_rounds="$(json_number_field "$data_terminal_path" "repair_rounds" || true)"
    data_record_count="$(json_number_field "$data_terminal_path" "record_count" || true)"
    data_result_summary="$(json_string_field "$data_terminal_path" "result_summary" || true)"
    data_answer_len="$(data_terminal_answer_len "$data_result_summary" || true)"
    data_action_failed="$(data_terminal_action_failed_count "$data_terminal_path" || true)"
  fi
  data_rounds="${data_rounds:-0}"
  data_repair_rounds="${data_repair_rounds:-0}"
  data_record_count="${data_record_count:-0}"
  data_answer_len="${data_answer_len:-0}"
  data_action_failed="${data_action_failed:-0}"
  {
    echo "exit_code=$rc"
    echo "log_file=$log"
    echo "data_terminal_path=$data_terminal_path"
    echo "data_terminal_status=$data_terminal_status"
    echo "data_rounds=$data_rounds"
    echo "data_repair_rounds=$data_repair_rounds"
    echo "data_record_count=$data_record_count"
    echo "data_action_failed=$data_action_failed"
    echo "data_answer_len=$data_answer_len"
    echo "data_result_summary=$data_result_summary"
    echo "tool_read_file=$(eval_count_tool_calls "$log" read_file)"
    echo "tool_repo_map=$(eval_count_tool_calls "$log" repo_map)"
    echo "tool_list_files=$(eval_count_tool_calls "$log" list_files)"
    echo "tool_log_query=$(eval_count_tool_calls "$log" log_query)"
    echo "tool_trace_query=$(eval_count_tool_calls "$log" trace_query)"
    echo "trace_query_dimension_families=$(eval_count_trace_query_dimension_families "$log")"
    echo "trace_query_root_cause_views=$(eval_count_trace_query_view_family "$log" 'root_cause_rank|frame_root_cause_bundle|frame_bundle')"
    echo "trace_query_wakeup_views=$(eval_count_trace_query_view_family "$log" 'wakeup_chain|causal_impact|frame_root_cause_bundle|frame_bundle')"
    echo "trace_query_blocking_views=$(eval_count_trace_query_view_family "$log" 'critical_blocking_calls|ipc_graph|frame_root_cause_bundle|frame_bundle')"
    echo "trace_query_timeline_views=$(eval_count_trace_query_view_family "$log" 'window_stats|thread_timeline|scheduler_latency_stats|frame_root_cause_bundle|frame_bundle')"
    echo "trace_query_resource_views=$(eval_count_trace_query_view_family "$log" 'window_stats|frame_root_cause_bundle|frame_bundle')"
    echo "trace_query_windowed_calls=$(eval_count_trace_query_windowed_calls "$log")"
    echo "trace_query_pid_filtered_calls=$(eval_count_trace_query_pid_filtered_calls "$log")"
    echo "trace_query_thread_filtered_calls=$(eval_count_trace_query_thread_filtered_calls "$log")"
    echo "trace_query_target_inherited=$(eval_count_trace_query_target_inherited "$log")"
    echo "trace_query_final_projection_blocks=$(eval_count_trace_query_final_projection_blocks "$out_file")"
    echo "runtime_artifact_attached=$runtime_attachment_kind"
    echo "runtime_authority_path=$(eval_runtime_authority_path "$runtime_attachment_kind" "$log")"
    echo "runtime_prestage_dispatches=$runtime_prestage_dispatches"
    echo "log_triage_dispatches=$log_triage_dispatches"
    echo "perf_triage_dispatches=$perf_triage_dispatches"
    echo "emit_log_triage_calls=$emit_log_triage_calls"
    echo "emit_perf_trace_calls=$emit_perf_trace_calls"
    echo "tool_mcp_read_resource=$(eval_count_tool_calls "$log" mcp_read_resource)"
    echo "repeated_mcp_resource_reads=$(eval_count_repeated_mcp_resource_reads "$log")"
    echo "mcp_tool_calls=$(eval_count_control_pattern 'DEBUG \[diag [^]]+\][^:]*phase=toolcall [^:]*tool=[A-Za-z0-9_-]+__[A-Za-z0-9_-]+' "$log")"
    echo "source_inventory_lens=$(eval_count_source_inventory_tool_calls "$log")"
    echo "repo_lens_discovery_hints=$(eval_count_repo_lens_discovery_hints "$log")"
    echo "transient_retry_checkpoints=$(eval_count_transient_retry_checkpoints "$log")"
    echo "unavailable_tool_attempts=$(eval_count_unavailable_tool_attempts "$log")"
    echo "checkpoint_continuation_broad_hint=$(eval_count_checkpoint_continuation_broad_hint "$log")"
    echo "closure_only_repeated=$(eval_count_closure_only_repeated "$log")"
    echo "mermaid_source_repair_applied=$(eval_count_mermaid_source_repairs "$log")"
    echo "repair_debt_checkpoints=$(eval_count_repair_debt_checkpoints "$log")"
    echo "repair_debt_close_ready_filters=$(eval_count_repair_debt_close_ready_filters "$log")"
    echo "repair_debt_principal_blocking_max=$(eval_max_repair_debt_checkpoint_class "$log" principal_blocking)"
    echo "repair_debt_surgical_grounding_max=$(eval_max_repair_debt_checkpoint_class "$log" surgical_grounding)"
    echo "repair_debt_advisory_max=$(eval_max_repair_debt_checkpoint_class "$log" advisory)"
    echo "tool_history_prunes=$(eval_count_control_pattern 'DEBUG \[diag [^]]+\][^:]*phase=prune TOOL HISTORY PRUNED' "$log")"
    echo "max_context_tokens_est=$(eval_max_context_tokens_estimate "$log")"
    echo "max_context_window=$(eval_max_context_window_tokens "$log")"
    echo "max_context_window_pct=$(eval_max_context_window_pct "$log")"
    echo "answer_contract_violations=$(eval_sum_answer_contract_violations "$log")"
    echo "answer_contract_strict_violations=$(eval_sum_answer_contract_strict_violations "$log")"
    echo "answer_contract_advisories=$(eval_sum_answer_contract_advisories "$log")"
    echo "answer_contract_lane_block_kind_violations=$(eval_sum_answer_contract_violations_for_section "$log" lane_block_kind)"
    echo "answer_contract_lane_block_kind_strict_violations=$(eval_sum_answer_contract_strict_violations_for_section "$log" lane_block_kind)"
    echo "answer_contract_lane_block_kind_advisories=$(eval_sum_answer_contract_advisories_for_section "$log" lane_block_kind)"
    echo "concrete_values=$(count_pattern 'concrete values' "$log")"
    echo "synthesis_runs=$(count_pattern 'SYNTHESIS prompt' "$log")"
    echo "function_boundary_push=$(count_pattern 'CRITICAL.*Incomplete' "$log")"
    echo "enumeration_push=$(count_pattern 'explorer\\.mid-loop\\.enumeration|Principal Enumeration Rows|成员清单补充|清单完整性补充' "$log")"
    echo "focus_warning=$(count_pattern 'Potential Focus' "$log")"
    echo "t11_gate_skip=$(count_pattern 'T1.1 gate.*skipping' "$log")"
    echo "t11_gate_run=$(count_pattern 'T1.1 gate.*running' "$log")"
    echo "dataflow_intent_lookup=$(count_pattern 'dataflowIntent=lookup' "$log")"
    echo "dataflow_intent_propagate=$(count_pattern 'dataflowIntent=propagate' "$log")"
    echo "midloop_inject=$(eval_count_midloop_injects "$log")"
    echo "analyze_refine_dispatches=$(eval_count_analyze_refine_dispatches "$log")"
    echo "read_loop_add_proof_selected=$(eval_count_read_loop_add_proof_selected "$log")"
    echo "read_loop_add_proof_consumed=$(eval_count_read_loop_add_proof_consumed "$log")"
    echo "parallel_sibling_skips=$(count_pattern 'skipping non-winning parallel explore sibling' "$log")"
    echo "mixed_origin_autocomplete_blocks=$(count_pattern 'accepted investigation closure cannot auto-complete mixed-origin explore window' "$log")"
    echo "finalizer_rejects=$(eval_count_finalizer_rejects "$log")"
    echo "degraded_read_answer_check_skips=$(eval_count_degraded_read_answer_check_skips "$log")"
    echo "wall_seconds=$(cat "$OUTDIR/run-$i.wall" 2>/dev/null || echo 0)"
    echo "pipeline_dispatches=$(count_pattern 'DEBUG \[diag [^]]+\] DISPATCH stage=' "$log")"
    echo "completion_lane_fired=$(eval_count_completion_lane_fired "$log")"
    echo "investigation_complete_calls=$(eval_count_tool_calls "$log" emit_investigation_complete)"
    echo "investigation_complete_rejects=$(eval_count_tool_rejects "$log" emit_investigation_complete)"
    echo "investigation_complete_accepted=$(eval_count_investigation_outcomes "$log" accepted)"
    echo "investigation_complete_downgraded=$(eval_count_investigation_outcomes "$log" downgraded)"
    echo "hypothesis_verdict_rejects=$(eval_count_tool_rejects "$log" emit_hypothesis_verdict)"
    echo "finalizer_rewrites=$(eval_count_finalizer_rewrites "$log")"
    echo "answer_chain_lines=$(count_pattern 'answer_chain' "$log")"
    # B6-F5 (post-shape consolidated audit, 2026-05-04): per-agent
    # LLM-turn counters. Each ReAct iteration logs exactly one
    # "[diag <agent>] iter=N ASSISTANT content_len=…" line, so
    # counting that suffix gives the actual model-turn count
    # uncontaminated by INIT msg / TOOLRESULT / MIDLOOP siblings.
    echo "analyzer_iters=$(eval_count_agent_iterations "$log" analyzer)"
    echo "explorer_iters=$(eval_count_agent_iterations "$log" explorer)"
    echo "extractor_iters=$(eval_count_agent_iterations "$log" extractor)"
    echo "finalizer_iters=$(eval_count_agent_iterations "$log" finalizer)"
    # R12 (post-shape 残留 audit, 2026-05-04): per-agent dispatch
    # counters distinct from per-iteration "ASSISTANT content_len="
    # lines. Operators previously misread `explorer_iters=40` as a
    # single long ReAct loop when it was 4 dispatches × ~10 iters
    # each. The orchestrator emits exactly one `[diag <agent>]
    # DISPATCH stage=… attempt=…` line per dispatch, so iter median
    # per dispatch = explorer_iters / explorer_dispatches.
    echo "analyzer_dispatches=$(eval_count_agent_dispatches "$log" analyzer)"
    echo "explorer_dispatches=$(eval_count_agent_dispatches "$log" explorer)"
    echo "extractor_dispatches=$(eval_count_agent_dispatches "$log" extractor)"
    echo "finalizer_dispatches=$(eval_count_agent_dispatches "$log" finalizer)"
    # G1 (post_v2_runtime_gap_remediation, 2026-05-04) repair-plan +
    # repair-exec telemetry. The orchestrator's retry-decision site
    # emits one repair_plan= line + one repair_exec= line per failed
    # validator pass.
    #
    #   repair_plan_lines      — total repair-plan trace lines
    #   repair_exec_lines      — total repair-exec trace lines (≤ repair_plan_lines)
    #   repair_exec_promote    — repair-exec lines whose remaining > 0
    #                            AND budget_downgrade=true (queue-state
    #                            advance signal; rebuild branch always
    #                            shows budget_downgrade=true on first
    #                            cluster, so this is a coarse upper bound)
    #   repair_exec_failloud   — repair-exec lines that surfaced fail_loud=true
    echo "repair_plan_lines=$(count_pattern 'repair_plan: ' "$log")"
    echo "repair_exec_lines=$(count_pattern 'repair_exec: ' "$log")"
    echo "repair_exec_promote=$(count_pattern 'repair_exec: .*remaining=[1-9].*budget_downgrade=true' "$log")"
    echo "repair_exec_failloud=$(count_pattern 'repair_exec: .*fail_loud=true' "$log")"
    # G5 (post_v2_runtime_gap_remediation, 2026-05-04) — semantic
    # quality reviewer dispatch + verdict telemetry.
    #   semantic_quality_dispatches  — reviewer dispatched this run
    #   semantic_quality_concerns    — reviewer-emitted concern count
    echo "semantic_quality_dispatches=$(eval_count_semantic_quality_dispatches "$log")"
    echo "semantic_quality_concerns=$(eval_count_semantic_quality_concerns "$log")"
    # STYLE-1 (§29.96.3) observation-only: sum of the orchestrator's
    # answer-style advisory WARN counts (Chinese AI-register filler
    # phrases in the final answer). Never part of any verdict.
    echo "ai_style_hits=$(eval_count_ai_style_hits "$log")"
    # G7 trigger-data observability (post_v2_runtime_gap_remediation,
    # 2026-05-04). strict_decode_remap fires when an LLM emit hits a
    # known misplaced-field pattern. Counts the per-Run frequency so
    # the G7 path-sensitive prescan ROI can be assessed from real
    # data — high counts here justify implementing G7, low counts
    # justify keeping it deferred.
    echo "strict_decode_remap_events=$(count_pattern 'strict_decode_remap.*misplaced field' "$log")"
    # The other two remap classes (batch-6 A4): a stringified value
    # where the schema wants a native array/object, and a native array
    # whose ELEMENTS are plain strings where the schema wants objects.
    # Both were previously uncountable (no log marker), hiding a
    # recurring emit-friction class from every eval sweep.
    echo "strict_decode_carrier_events=$(count_pattern 'strict_decode_remap. string-carrier field' "$log")"
    echo "strict_decode_element_shape_events=$(count_pattern 'strict_decode_remap. array-element shape field' "$log")"
    # AnswerDocument has an older, lossless compatibility path for a whole
    # blocks[] array sent as one JSON string. It is intentionally distinct
    # from strict_decode_remap and must be observable before deciding whether
    # prompt teaching needs simplification. Timestamp anchoring prevents a
    # model/source quotation of the warning from inflating the metric.
    echo "answer_document_blocks_string_recovery_events=$(eval_count_control_pattern 'WARN \[emit_answer_document\] blocks\[\] arrived as JSON-encoded string; re-parsed via flat-mode tolerance path' "$log")"
    echo "investigation_aggregate_facts_string_recovery_events=$(eval_count_control_pattern 'WARN \[emit_investigation_complete\] aggregate_facts arrived as JSON-encoded string; re-parsed losslessly' "$log")"
  } >"$metrics"
}

# write_verdict <verdict-file> <cleaned-string> [extra-reasons...]
#
# Shared EXPECT_CONTAINS / EXPECT_NOT_CONTAINS / EXPECT_MATCHES_REGEX /
# EXPECT_SECTIONS matcher. cleaned is the full-answer bytes the verdict checks
# against — mode-specific upstream (scope_stdout output for read, plan
# JSON for plan, post-apply fixture bytes for apply). extra-reasons
# are pre-seeded failure tokens from mode-specific pre-checks (e.g.
# "no_plan_regex:...", "apply_exit:1", "no_log_regex:...");
# any non-empty value forces FAIL even if EXPECT_* all match.
write_verdict() {
  local verdict_file="$1" cleaned="$2"
  shift 2
  local extra_reasons=("$@")
  local pass=1
  local reasons=()
  if (( ${#extra_reasons[@]} > 0 )); then
    reasons=("${extra_reasons[@]}")
    pass=0
  fi

  # Global min-length sanity filter (2026-04-14 deferred #10): by default any
  # answer body shorter than 20 non-whitespace characters is a
  # fragment — "type" (Go keyword picked by bug #14), "3" (df1 count
  # hallucination), "• **type" (round-4 truncation), etc. The
  # threshold is low enough to allow a legitimate short single-symbol
  # answer like "explorer (foo.go:12)" (~25 chars) to pass. For
  # write-mode plan.json / post-apply source files the 20-char floor
  # is also safe: an empty plan JSON is 2 bytes ('{}') and a
  # post-apply file erased to zero bytes would obviously fail here.
  # Cases with a typed output contract that intentionally returns a
  # short scalar can set MIN_OUTPUT_CHARS=1 instead of padding the
  # product answer just to satisfy the harness.
  local stripped
  stripped="$(LC_ALL=C tr -d '[:space:]' <<<"$cleaned")"
  local min_output_chars="$MIN_OUTPUT_CHARS"
  if ! [[ "$min_output_chars" =~ ^[0-9]+$ ]]; then
    min_output_chars=20
  fi
  if (( min_output_chars > 0 && ${#stripped} < min_output_chars )); then
    pass=0
    reasons+=("too_short:${#stripped}chars")
  fi

  # Case-insensitive substring matching across all three lists.
  # Case-sensitive matching (grep -F without -i) was historically
  # chosen but produces false negatives when case conventions
  # diverge between case-file authors (often lowercase tokens) and
  # LLM answers (proper-noun / class-name capitalisation). The
  # 2026-04-21 logtri_rust failure is the canonical trace:
  # EXPECT_CONTAINS='rust' vs. answer 'Rust 运行时' — 25 hits
  # case-insensitive, 0 case-sensitive. Matching uniformly treats
  # EXPECT_CONTAINS / EXPECT_NOT_CONTAINS / EXPECT_SECTIONS as
  # "this concept must appear" rather than "this exact byte
  # sequence must appear"; if a case ever legitimately needs the
  # latter, EXPECT_MATCHES_REGEX is the explicit case-sensitive
  # channel.
  #
  # EVALFIX h5 (§29.64/§29.67): the literal channels go through
  # eval_expect_token_present (runner_lib.sh), which adds
  # digit-boundary guards on digit-edged tokens so banned `×3` can
  # no longer bite `×39` and positive `4次(` can no longer be
  # satisfied by `14次(`. Non-digit-edged tokens keep the exact
  # historical substring semantics.
  if [[ -n "$EXPECT_CONTAINS" ]]; then
    for needle in $EXPECT_CONTAINS; do
      if ! eval_expect_token_present "$needle" "$cleaned"; then
        pass=0
        reasons+=("missing:$needle")
      fi
    done
  fi
  if [[ -n "$EXPECT_NOT_CONTAINS" ]]; then
    for needle in $EXPECT_NOT_CONTAINS; do
      if eval_expect_token_present "$needle" "$cleaned"; then
        pass=0
        reasons+=("banned:$needle")
      fi
    done
  fi

  # EXPECT_MATCHES_REGEX: newline-separated ERE patterns (IFS hack so
  # whitespace inside a pattern is preserved — regex alternation
  # typically has no spaces but user patterns might). ALL must match.
  if [[ -n "$EXPECT_MATCHES_REGEX" ]]; then
    local old_ifs="$IFS"
    IFS=$'\n'
    for rx in $EXPECT_MATCHES_REGEX; do
      [[ -z "$rx" ]] && continue
      if ! LC_ALL=C grep -aEq -- "$rx" <<<"$cleaned"; then
        pass=0
        reasons+=("no_regex_match:${rx}")
      fi
    done
    IFS="$old_ifs"
  fi

  # EXPECT_MATCHES_TEXT_REGEX: newline-separated ERE patterns over the answer
  # after newline/tab folding. This keeps rich sectioned answers eligible for
  # co-occurrence checks without forcing unrelated concepts onto one rendered
  # line just to satisfy grep's line-oriented matching model.
  if [[ -n "$EXPECT_MATCHES_TEXT_REGEX" ]]; then
    local folded old_ifs
    folded="$(LC_ALL=C tr '\n\r\t' '   ' <<<"$cleaned")"
    old_ifs="$IFS"
    IFS=$'\n'
    for rx in $EXPECT_MATCHES_TEXT_REGEX; do
      [[ -z "$rx" ]] && continue
      if ! LC_ALL=C grep -aEq -- "$rx" <<<"$folded"; then
        pass=0
        reasons+=("no_text_regex_match:${rx}")
      fi
    done
    IFS="$old_ifs"
  fi

  # Eval-only structural oracle for cases that explicitly require a relation
  # diagram. Production answer validation remains typed and independent; this
  # check only keeps the harness from signing a node-only Mermaid block green.
  if [[ -n "$EXPECT_MERMAID_MIN_EDGES" ]]; then
    if ! [[ "$EXPECT_MERMAID_MIN_EDGES" =~ ^[0-9]+$ ]]; then
      pass=0
      reasons+=("invalid_mermaid_min_edges:${EXPECT_MERMAID_MIN_EDGES}")
    else
      local mermaid_edges
      mermaid_edges="$(eval_mermaid_edge_count "$cleaned")"
      if (( mermaid_edges < EXPECT_MERMAID_MIN_EDGES )); then
        pass=0
        reasons+=("mermaid_edges:${mermaid_edges}<${EXPECT_MERMAID_MIN_EDGES}")
      fi
    fi
  fi

  # Eval-only topology coverage oracle. Unlike the edge-count check, this
  # distinguishes a connected relationship view from a graph that declares
  # requested participants but leaves most of them isolated.
  if [[ -n "$EXPECT_MERMAID_MIN_INCIDENT_NODES" ]]; then
    if ! [[ "$EXPECT_MERMAID_MIN_INCIDENT_NODES" =~ ^[0-9]+$ ]]; then
      pass=0
      reasons+=("invalid_mermaid_min_incident_nodes:${EXPECT_MERMAID_MIN_INCIDENT_NODES}")
    else
      local mermaid_incident_nodes
      mermaid_incident_nodes="$(eval_mermaid_incident_node_count "$cleaned")"
      if (( mermaid_incident_nodes < EXPECT_MERMAID_MIN_INCIDENT_NODES )); then
        pass=0
        reasons+=("mermaid_incident_nodes:${mermaid_incident_nodes}<${EXPECT_MERMAID_MIN_INCIDENT_NODES}")
      fi
    fi
  fi

  # EVAL-B1-R11/E1 (2026-07-30): optional principal-answer checks run
  # against the model-authored visible answer before deterministic trace
  # projection supplements. A footer may provide useful audit context, but
  # it must not satisfy facts that the principal answer omitted or got wrong.
  if [[ -n "$EXPECT_PRINCIPAL_CONTAINS$EXPECT_PRINCIPAL_NOT_CONTAINS$EXPECT_PRINCIPAL_MATCHES_REGEX$EXPECT_PRINCIPAL_MATCHES_TEXT_REGEX" ]]; then
    if [[ -n "$MODE" && "$MODE" != "read" ]]; then
      pass=0
      reasons+=("principal_oracle_requires_read_mode")
    else
      if [[ -n "$EXPECT_PRINCIPAL_CONTAINS" ]]; then
        for needle in $EXPECT_PRINCIPAL_CONTAINS; do
          if ! eval_expect_token_present "$needle" "$principal_cleaned"; then
            pass=0
            reasons+=("missing_principal:$needle")
          fi
        done
      fi
      if [[ -n "$EXPECT_PRINCIPAL_NOT_CONTAINS" ]]; then
        for needle in $EXPECT_PRINCIPAL_NOT_CONTAINS; do
          if eval_expect_token_present "$needle" "$principal_cleaned"; then
            pass=0
            reasons+=("banned_principal:$needle")
          fi
        done
      fi
      if [[ -n "$EXPECT_PRINCIPAL_MATCHES_REGEX" ]]; then
        local principal_old_ifs="$IFS"
        IFS=$'\n'
        for rx in $EXPECT_PRINCIPAL_MATCHES_REGEX; do
          [[ -z "$rx" ]] && continue
          if ! LC_ALL=C grep -aEq -- "$rx" <<<"$principal_cleaned"; then
            pass=0
            reasons+=("no_principal_regex_match:${rx}")
          fi
        done
        IFS="$principal_old_ifs"
      fi
      if [[ -n "$EXPECT_PRINCIPAL_MATCHES_TEXT_REGEX" ]]; then
        local principal_folded principal_old_ifs
        principal_folded="$(LC_ALL=C tr '\n\r\t' '   ' <<<"$principal_cleaned")"
        principal_old_ifs="$IFS"
        IFS=$'\n'
        for rx in $EXPECT_PRINCIPAL_MATCHES_TEXT_REGEX; do
          [[ -z "$rx" ]] && continue
          if ! LC_ALL=C grep -aEq -- "$rx" <<<"$principal_folded"; then
            pass=0
            reasons+=("no_principal_text_regex_match:${rx}")
          fi
        done
        IFS="$principal_old_ifs"
      fi
    fi
  fi

  # EVAL-B51-ORACLE1: an opt-in terminal primary-body oracle. Source-symbols
  # repeated only in citations, recovery diagnostics, or raw rejected model
  # text cannot green-light an incorrect conclusion. This is an eval-only
  # scope from private render ownership; it never influences product routing.
  if [[ -n "$EXPECT_PRIMARY_CONTAINS$EXPECT_PRIMARY_NOT_CONTAINS$EXPECT_PRIMARY_MATCHES_REGEX$EXPECT_PRIMARY_MATCHES_TEXT_REGEX" ]]; then
    if [[ -n "$MODE" && "$MODE" != "read" ]]; then
      pass=0
      reasons+=("primary_oracle_requires_read_mode")
    else
      if [[ -n "$EXPECT_PRIMARY_CONTAINS" ]]; then
        for needle in $EXPECT_PRIMARY_CONTAINS; do
          if ! eval_expect_token_present "$needle" "$primary_cleaned"; then
            pass=0
            reasons+=("missing_primary:$needle")
          fi
        done
      fi
      if [[ -n "$EXPECT_PRIMARY_NOT_CONTAINS" ]]; then
        for needle in $EXPECT_PRIMARY_NOT_CONTAINS; do
          if eval_expect_token_present "$needle" "$primary_cleaned"; then
            pass=0
            reasons+=("banned_primary:$needle")
          fi
        done
      fi
      if [[ -n "$EXPECT_PRIMARY_MATCHES_REGEX" ]]; then
        local primary_old_ifs="$IFS"
        IFS=$'\n'
        for rx in $EXPECT_PRIMARY_MATCHES_REGEX; do
          [[ -z "$rx" ]] && continue
          if ! LC_ALL=C grep -aEq -- "$rx" <<<"$primary_cleaned"; then
            pass=0
            reasons+=("no_primary_regex_match:${rx}")
          fi
        done
        IFS="$primary_old_ifs"
      fi
      if [[ -n "$EXPECT_PRIMARY_MATCHES_TEXT_REGEX" ]]; then
        local primary_folded primary_old_ifs
        primary_folded="$(LC_ALL=C tr '\n\r\t' '   ' <<<"$primary_cleaned")"
        primary_old_ifs="$IFS"
        IFS=$'\n'
        for rx in $EXPECT_PRIMARY_MATCHES_TEXT_REGEX; do
          [[ -z "$rx" ]] && continue
          if ! LC_ALL=C grep -aEq -- "$rx" <<<"$primary_folded"; then
            pass=0
            reasons+=("no_primary_text_regex_match:${rx}")
          fi
        done
        IFS="$primary_old_ifs"
      fi
    fi
  fi

  # EXPECT_SECTIONS: space-separated literal tokens; ALL must appear.
  # Intended for comparison-shape questions where the answer must
  # symmetrically mention both sides (A AND B). Semantically identical
  # to EXPECT_CONTAINS but spelled separately so summary reasons
  # distinguish "missing symmetric section" from "missing load-bearing
  # identifier".
  if [[ -n "$EXPECT_SECTIONS" ]]; then
    for needle in $EXPECT_SECTIONS; do
      if ! eval_expect_token_present "$needle" "$cleaned"; then
        pass=0
        reasons+=("missing_section:$needle")
      fi
    done
  fi

  # EXPECT_DIMENSIONS: space-separated typed answer dimensions whose semantic
  # values must be visible in the checked output. Unlike EXPECT_SECTIONS, this
  # does not require a literal heading/label such as "package"; cases declare
  # the expected values via EXPECT_DIMENSION_VALUES_<DIM>. This keeps evals
  # aligned with functional correctness when a localized or tabular answer
  # carries every requested value without using the English section label.
  if [[ -n "$EXPECT_DIMENSIONS" ]]; then
    local dim dim_key values_var values value regex_var regexes old_ifs rx
    for dim in $EXPECT_DIMENSIONS; do
      dim_key="$(eval_env_key "$dim")"
      values_var="EXPECT_DIMENSION_VALUES_${dim_key}"
      values="${!values_var:-}"
      regex_var="EXPECT_DIMENSION_REGEX_${dim_key}"
      regexes="${!regex_var:-}"
      if [[ -n "$values" ]]; then
        for value in $values; do
          if ! eval_expect_token_present "$value" "$cleaned"; then
            pass=0
            reasons+=("missing_dimension:${dim}:${value}")
          fi
        done
        continue
      fi
      if [[ -n "$regexes" ]]; then
        old_ifs="$IFS"
        IFS=$'\n'
        for rx in $regexes; do
          [[ -z "$rx" ]] && continue
          if ! LC_ALL=C grep -aEq -- "$rx" <<<"$cleaned"; then
            pass=0
            reasons+=("missing_dimension_regex:${dim}:${rx}")
          fi
        done
        IFS="$old_ifs"
        continue
      fi
      if ! eval_expect_token_present "$dim" "$cleaned"; then
        pass=0
        reasons+=("missing_dimension:$dim")
      fi
    done
  fi

  # EXPECT_INVENTORY_ROWSETS: optional eval-only typed oracle for inventory
  # cases. Each row-set is declared by the case file with newline-separated
  # EXPECT_INVENTORY_ROWS_<ROWSET>, where every row is a pipe-separated set of
  # literal tokens that must co-occur in the checked output. This catches
  # category row/count mismatches without turning production routing into
  # keyword or model-prose logic. A case may declare
  # EXPECT_INVENTORY_SECTION_LABEL_<ROWSET> as the preferred visible section,
  # plus EXPECT_INVENTORY_ROW_MARKER_<ROWSET> as the stable group discriminator.
  # A correct marker-bearing heading may use different presentation wording;
  # heading-free answers fall back to structurally visible location rows.
  if [[ -n "$EXPECT_INVENTORY_ROWSETS" ]]; then
    local inventory_reason
    while IFS= read -r inventory_reason; do
      [[ -z "$inventory_reason" ]] && continue
      pass=0
      reasons+=("$inventory_reason")
    done < <(eval_inventory_rowset_reasons "${primary_cleaned:-$cleaned}")
  fi

  if [[ $pass -eq 1 ]]; then
    echo "PASS" >"$verdict_file"
  else
    printf 'FAIL %s\n' "${reasons[*]}" >"$verdict_file"
  fi
}

# B1610: one complete existing matcher invocation per declared delivery file.
# Never concatenate targets; retain each verdict and its exact declared path.
# Global delivery/log/plan failures join the aggregate once, independently of
# file-level content results (a verified delivery is not an oracle PASS).
write_post_apply_scope_verdict() {
  local verdict_file="$1" source="$2" run_id="$3"
  shift 3
  local reasons=("$@")
  local index=0 path resolved content file_verdict status
  local receipt="$OUTDIR/run-$run_id.post-apply-scopes.tsv"
  printf 'index\tpath\tverdict\n' >"$receipt"
  for path in "${POST_APPLY_SCOPE_FILES[@]}"; do
    index=$((index + 1))
    file_verdict="$OUTDIR/run-$run_id.post-apply-$index.verdict"
    if resolved="$(eval_post_apply_scope_source_file "$source" "$path")"; then
      if content="$(cat "$resolved")"; then
        write_verdict "$file_verdict" "$content"
      else
        printf 'FAIL unreadable\n' >"$file_verdict"
      fi
    else
      printf 'FAIL %s\n' "${resolved:-path_validation_failed}" >"$file_verdict"
    fi
    status="$(cat "$file_verdict")"
    printf '%s\t%s\t%s\n' "$index" "$path" "$status" >>"$receipt"
    if [[ "$status" != "PASS" ]]; then
      reasons+=("post_apply_file:$path:${status#FAIL }")
    fi
  done
  if (( ${#reasons[@]} == 0 )); then
    printf 'PASS\n' >"$verdict_file"
  else
    printf 'FAIL %s\n' "${reasons[*]}" >"$verdict_file"
  fi
}

run_one() {
  local i="$1"
  local run_started_epoch
  run_started_epoch="$(date +%s)"
  local out="$OUTDIR/run-$i.out"
  local verdict="$OUTDIR/run-$i.verdict"
  # Per-run log dir so we don't accidentally pick up an unrelated log.
  local logdir="$OUTDIR/run-$i.logs"
  mkdir -p "$logdir"

  local rc=0
  local scratch=""
  local oracle_repo_root="$ROOT"
  local apply_scratch=""
  local plan=""
  local plan_written=0
  local commandless_binding=""
  local apply_attempted=0
  local write_apply_result="$OUTDIR/run-$i.write-apply.json"

  case "$MODE" in
    plan|apply)
      if [[ -n "$MULTIREPO" ]]; then
        scratch="$OUTDIR/run-$i.parent"
      else
        scratch="$OUTDIR/run-$i.repo"
      fi
      plan="$OUTDIR/run-$i.plan.json"
      if [[ -n "$MULTIREPO" ]]; then
        if ! setup_multirepo_scratch "$scratch"; then
          echo "FAIL multirepo_setup_fail" >"$verdict"
          echo "run $i: FAIL multirepo_setup_fail" >&2
          return
        fi
        apply_scratch="$scratch/$MULTIREPO_WRITE_ROOT"
        if [[ ! -d "$apply_scratch/.git" ]]; then
          echo "FAIL multirepo_write_root_missing:$MULTIREPO_WRITE_ROOT" >"$verdict"
          echo "run $i: FAIL multirepo_write_root_missing:$MULTIREPO_WRITE_ROOT" >&2
          return
        fi
      else
        if ! setup_scratch "$scratch"; then
          echo "FAIL setup_fail" >"$verdict"
          echo "run $i: FAIL setup_fail" >&2
          return
        fi
        apply_scratch="$scratch"
      fi
      # Freeze the delivery base before ANY model call or applied checkpoint.
      # Resume-time HEAD and ref timestamps are not seed authorities.
      if ! python3 "$ROOT/eval/write_delivery_materialize.py" capture --repo "$apply_scratch" --seed "$OUTDIR/run-$i.delivery-seed.json"; then
        echo "FAIL delivery_seed_capture_failed" >"$verdict"
        echo "run $i: FAIL delivery_seed_capture_failed" >&2
        return
      fi
      # write_enabled is yaml-only (no CLI flag). Export the fixture
      # yaml only for the write steps; unset on exit so a subsequent
      # read-mode run in the same process would not inherit the gate.
      export CODRAX_SETTINGS="$ROOT/eval/fixtures/write_enabled.yaml"
      if [[ "$MODE" == "apply" && "$COMMANDLESS_APPLY" == "1" ]]; then
        apply_attempted=1
        run_commandless_apply_step "$i" "$out" "$logdir" "$scratch"
        rc=$?
        commandless_binding="$OUTDIR/run-$i.commandless.json"
        plan=""
        if python3 -B "$ROOT/eval/write_commandless.py" "$OUTDIR" "$i" "$apply_scratch"; then
          plan="$(eval_json_top_string_field "$commandless_binding" plan_path || true)"
        else
          echo "FAIL commandless_binding_failed" >"$verdict"
          return
        fi
        if [[ -n "$plan" && -f "$plan" ]]; then
          plan_written=1
        fi
      else
        run_plan_step "$i" "$out" "$logdir" "$scratch" "$plan"
        rc=$?
        if [[ -f "$plan" ]]; then
          plan_written=1
        fi
        # EVALGUARD 件5 (eval_audit_process_20260719.md 附注, 2026-07-19):
        # archive the plan-step original as an immutable per-step generation
        # BEFORE apply runs. The engine deliberately mirrors the ACTIVE plan
        # back to the --plan-file path across replan rounds
        # (mirrorActivePlanToImportFile), so after an apply step with replans
        # run-N.plan.json only ever shows the LAST generation — the zod
        # 20260719 audit had to reconstruct the plan-step plan from
        # plan-*.final.json side artifacts. run-N.plan-1.json = plan-step
        # original; run-N.plan-2.json = the post-apply live-plan mirror when
        # it differs (replan generations and/or apply stamps — applied_at /
        # applied_commit_sha / approval / apply_checkpoint; intermediate
        # replan generations remain in the engine's plan-<id>.final.json
        # side artifacts).
        if [[ $plan_written -eq 1 ]]; then
          cp "$plan" "$OUTDIR/run-$i.plan-1.json"
        fi
        if [[ "$MODE" == "apply" && $rc -eq 0 && $plan_written -eq 1 ]]; then
          apply_attempted=1
          run_apply_step "$i" "$out" "$logdir" "$scratch" "$plan"
          rc=$?
          if [[ -f "$plan" ]] && ! cmp -s "$plan" "$OUTDIR/run-$i.plan-1.json"; then
            cp "$plan" "$OUTDIR/run-$i.plan-2.json"
          fi
        fi
      fi
      unset CODRAX_SETTINGS
      ;;
    *)
      if [[ -n "$DATA_FIXTURE" ]]; then
        scratch="$OUTDIR/run-$i.data"
        if ! setup_data_scratch "$scratch"; then
          echo "FAIL data_setup_fail" >"$verdict"
          echo "run $i: FAIL data_setup_fail" >&2
          return
        fi
        oracle_repo_root="$scratch"
        run_read_step "$i" "$out" "$logdir" "$scratch"
        rc=$?
      elif [[ -n "$MULTIREPO" ]]; then
        scratch="$OUTDIR/run-$i.parent"
        if ! setup_multirepo_scratch "$scratch"; then
          echo "FAIL multirepo_setup_fail" >"$verdict"
          echo "run $i: FAIL multirepo_setup_fail" >&2
          return
        fi
        oracle_repo_root="$scratch"
        # The multirepo-basic fixture has three sub-repos and most
        # mr_* eval cases assume every one is active. Phase 0
        # (2026-05-08) lowered the default cap from 3 → 2 for
        # production; export the eval-specific override so the
        # routing fold keeps all three resident. CAP env overrides
        # the yaml at run time for cases (e.g. mr_inactive_path)
        # that need a smaller cap to make a sub-repo fall outside
        # the active set. Single-repo cases bypass this branch and
        # continue to read the operator's default config.
        local settings_yaml="$ROOT/eval/fixtures/multirepo_settings.yaml"
        if [[ -n "$CAP" ]]; then
          local capped_yaml="$OUTDIR/run-$i.settings.yaml"
          sed -E "s/^(multi_repo_max_active:).*/\1 ${CAP}/" "$settings_yaml" >"$capped_yaml"
          settings_yaml="$capped_yaml"
        fi
        export CODRAX_SETTINGS="$settings_yaml"
        run_read_step "$i" "$out" "$logdir" "$scratch"
        rc=$?
        unset CODRAX_SETTINGS
      elif [[ -n "$FIXTURE" ]]; then
        # Read-mode single-repo fixture: the question runs against a
        # git-init'd copy of eval/fixtures/$FIXTURE instead of the
        # codrax repo itself. This is how non-Go single-repo coverage
        # works — same setup_scratch as write mode, no write gating.
        scratch="$OUTDIR/run-$i.repo"
        if ! setup_scratch "$scratch"; then
          echo "FAIL setup_fail" >"$verdict"
          echo "run $i: FAIL setup_fail" >&2
          return
        fi
        oracle_repo_root="$scratch"
        run_read_step "$i" "$out" "$logdir" "$scratch"
        rc=$?
      else
        local had_settings_env=0
        local prior_settings_env=""
        if [[ ${CODRAX_SETTINGS+x} ]]; then
          had_settings_env=1
          prior_settings_env="$CODRAX_SETTINGS"
        fi
        if [[ -n "$SETTINGS" ]]; then
          export CODRAX_SETTINGS="$ROOT/$SETTINGS"
        fi
        run_read_step "$i" "$out" "$logdir"
        rc=$?
        if [[ -n "$SETTINGS" ]]; then
          if [[ $had_settings_env -eq 1 ]]; then
            export CODRAX_SETTINGS="$prior_settings_env"
          else
            unset CODRAX_SETTINGS
          fi
        fi
      fi
      ;;
  esac

  # Aggregate every log file in this run's dedicated logdir. Data-route
  # executions can create multiple codrax-*.log files for one logical run; using
  # only the latest log loses route/result control lines and creates false
  # no_log_regex failures. MODE=apply also benefits by keeping plan/apply
  # control logs visible to metrics.
  local log
  log="$(ls -t "$logdir"/codrax-*.log 2>/dev/null | head -1)"
  if [[ -n "$log" ]]; then
    local all_log="$OUTDIR/run-$i.logs.all.log"
    : >"$all_log"
    local lf
    for lf in $(ls -tr "$logdir"/codrax-*.log 2>/dev/null); do
      {
        echo
        echo "===== $lf ====="
        cat "$lf"
      } >>"$all_log"
    done
    log="$all_log"
  fi
  echo "$(( $(date +%s) - run_started_epoch ))" >"$OUTDIR/run-$i.wall"
  write_metrics "$i" "$rc" "$log" "$out"

  # Verdict source bytes selection by MODE.
  local cleaned=""
  local principal_cleaned=""
  local primary_cleaned=""
  local extra_reasons=()
  case "$MODE" in
    plan)
      if [[ -f "$plan" ]]; then
        cleaned="$(cat "$plan")"
      else
        extra_reasons+=("plan_not_written")
      fi
      ;;
    apply)
      if [[ $plan_written -ne 1 ]]; then
        extra_reasons+=("plan_not_written")
      fi
      if [[ $apply_attempted -ne 1 ]]; then
        extra_reasons+=("apply_not_run")
      fi
      # Apply happens inside a worktree (L5 red line: worktree is the
      # write sandbox; the scratch/ main repo HEAD bytes never change
      # automatically). Post-apply content therefore lives under the
      # worktree path, NOT the scratch repo root. ChangePlan records
      # the worktree path in WorktreePath once apply fires, provided
      # pipeline_keep_worktree_on_success: true in the yaml (which
      # eval/fixtures/write_enabled.yaml sets).
      #
      # Reconstruct only the final workflow receipt's retained checkpoints
      # against the pre-model seed. No timestamp ordering, arbitrary refs, or
      # live-worktree fallback can establish durable delivery. Missing proof
      # is always a verdict failure; scratch is diagnostic input only then.
      apply_source="$(eval_materialize_write_apply_source "$plan" "$OUTDIR" "$apply_scratch" "$i" "$commandless_binding" || true)"
      if [[ -z "$apply_source" ]]; then
        apply_source="$apply_scratch"
        if [[ -f "$plan" ]]; then
          extra_reasons+=("worktree_discarded_or_missing")
          extra_reasons+=("delivery_materialization_invalid:$(eval_json_top_string_field "$OUTDIR/run-$i.materialization.json" reason_code || true)")
        fi
      elif [[ ! "$apply_source" -ef "$OUTDIR/run-${i}.applied-tree" && -f "$plan" ]]; then
        # Exact directory identity, not spelling (TMPDIR can contain //).
        # An unexpected non-durable source is never accepted as delivery.
        extra_reasons+=("durable_apply_ref_missing")
      fi
      if [[ -n "$POST_APPLY_FILES" ]]; then
        # Each declared file goes separately through write_verdict below.
        # Do not build an all-files/README carrier for the plural oracle.
        cleaned=""
      elif [[ -n "$POST_APPLY_FILE" ]]; then
        local single_apply_file=""
        if single_apply_file="$(eval_post_apply_scope_source_file "$apply_source" "$POST_APPLY_FILE")"; then
          cleaned="$(cat "$single_apply_file")"
        else
          extra_reasons+=("post_apply_file_missing:$POST_APPLY_FILE")
        fi
      else
        cleaned="$(eval_collect_apply_source_text "$apply_source" || true)"
      fi
      eval_write_apply_result_record "$write_apply_result" "$plan" "$OUTDIR" "$apply_scratch" "$plan_written" "$apply_attempted" "$ALLOW_UNVERIFIED_APPLY" "$commandless_binding"
      if [[ "$ALLOW_UNVERIFIED_APPLY" != "1" && $plan_written -eq 1 && $apply_attempted -eq 1 ]]; then
        local write_plan_id write_report_exists write_report_plan_id write_report_channel write_report_passed
        local write_final_exists write_final_plan_id write_final_run_status write_final_verdict write_final_reason_code
        write_plan_id="$(eval_json_top_string_field "$write_apply_result" plan_id || true)"
        write_report_exists="$(eval_json_top_bool_field "$write_apply_result" report_exists || true)"
        write_report_plan_id="$(eval_json_top_string_field "$write_apply_result" report_plan_id || true)"
        write_report_channel="$(eval_json_top_string_field "$write_apply_result" report_channel || true)"
        write_report_passed="$(eval_json_top_bool_field "$write_apply_result" report_passed || true)"
        write_final_exists="$(eval_json_top_bool_field "$write_apply_result" final_report_exists || true)"
        write_final_plan_id="$(eval_json_top_string_field "$write_apply_result" final_plan_id || true)"
        write_final_run_status="$(eval_json_top_string_field "$write_apply_result" final_run_status || true)"
        write_final_verdict="$(eval_json_top_string_field "$write_apply_result" final_verdict || true)"
        write_final_reason_code="$(eval_json_top_string_field "$write_apply_result" final_reason_code || true)"
        if [[ "$write_report_exists" != "true" ]]; then
          extra_reasons+=("write_report_missing")
        else
          if [[ -z "$write_report_plan_id" ]]; then
            extra_reasons+=("write_report_plan_missing")
          elif [[ -n "$write_plan_id" && "$write_report_plan_id" != "$write_plan_id" ]]; then
            extra_reasons+=("write_report_plan_mismatch")
          fi
          if [[ "$write_report_channel" != "post_apply_verify" ]]; then
            extra_reasons+=("write_report_channel:${write_report_channel:-missing}")
          fi
          if [[ "$write_report_passed" != "true" ]]; then
            extra_reasons+=("write_report_failed")
          fi
        fi
        if [[ "$write_final_exists" != "true" ]]; then
          extra_reasons+=("write_final_report_missing")
        else
          if [[ -z "$write_final_plan_id" ]]; then
            extra_reasons+=("write_final_plan_missing")
          elif [[ -n "$write_plan_id" && "$write_final_plan_id" != "$write_plan_id" ]]; then
            extra_reasons+=("write_final_plan_mismatch")
          fi
          if [[ "$write_final_run_status" != "complete" ]]; then
            extra_reasons+=("write_final_run_status:${write_final_run_status:-missing}")
          fi
          if [[ "$write_final_verdict" != "verified" ]]; then
            extra_reasons+=("write_final_verdict:${write_final_verdict:-missing}:${write_final_reason_code:-missing}")
          fi
        fi
      fi
      ;;
    *)
      cleaned="$(scope_stdout "$out")"
      local surface_reason
      if surface_reason="$(eval_load_answer_surfaces "$log" "$OUTDIR/run-$i")"; then
        principal_cleaned="$(cat "$OUTDIR/run-$i.principal.md")"
        primary_cleaned="$(cat "$OUTDIR/run-$i.primary.md")"
      elif eval_requires_answer_surfaces; then
        extra_reasons+=("${surface_reason:-answer_surface_receipt_unreadable}")
      fi
      if (( rc != 0 )); then
        extra_reasons+=("read_exit:$rc")
      fi
      if LC_ALL=C grep -aqF '(no result)' <<<"$cleaned"; then
        extra_reasons+=("no_result")
      fi
      if [[ "$ALLOW_DEGRADED_READ_ANSWER" != "1" ]]; then
        local degraded_check_skips
        degraded_check_skips="$(eval_count_degraded_read_answer_check_skips "$log")"
        if [[ "$degraded_check_skips" -gt 0 ]]; then
          extra_reasons+=("degraded_answer_checks_skipped:$degraded_check_skips")
        fi
      fi
      if [[ -n "$DATA_FIXTURE" ]]; then
        local terminal_path terminal_status
        terminal_path="$(latest_data_terminal_path "$log" || true)"
        if [[ -z "$terminal_path" ]]; then
          extra_reasons+=("data_terminal_missing")
        elif [[ ! -f "$terminal_path" ]]; then
          extra_reasons+=("data_terminal_file_missing:$terminal_path")
        else
          terminal_status="$(json_string_field "$terminal_path" "status" || true)"
          case "$terminal_status" in
            complete|completed)
              ;;
            "")
              extra_reasons+=("data_terminal_status_missing")
              ;;
            *)
              extra_reasons+=("data_terminal_status:$terminal_status")
              ;;
          esac
        fi
      fi
      ;;
  esac

  # PLAN_EXPECT_REGEX keeps the terminal plan for ordinary plan/apply runs.
  # A terminal proof-only plan may delegate this content oracle only to the
  # formal final delivery's validated applied source-owner plans. Verification
  # above still belongs to the terminal plan; never substitute an older report.
  # Newline-separated ERE patterns are unchanged; ALL must match.
  if [[ -n "$MODE" && "$MODE" != "read" && -n "$PLAN_EXPECT_REGEX" ]]; then
    if [[ ! -f "$plan" ]]; then
      extra_reasons+=("no_plan_file")
    else
      local plan_oracle="$plan"
      if [[ "$MODE" == "apply" ]]; then
        if ! plan_oracle="$(eval_resolve_write_plan_oracle_source "$plan" "$OUTDIR" "$apply_scratch" "$apply_source" "$i" "$commandless_binding")"; then
          local plan_oracle_reason
          plan_oracle_reason="$(eval_json_top_string_field "$OUTDIR/run-$i.plan-oracle.json" reason || true)"
          extra_reasons+=("plan_oracle_source_invalid:${plan_oracle_reason:-resolution_failed}")
          plan_oracle=""
        fi
      fi
      local old_ifs="$IFS"
      IFS=$'\n'
      for rx in $PLAN_EXPECT_REGEX; do
        [[ -z "$rx" ]] && continue
        [[ -n "$plan_oracle" ]] || continue
        if ! grep -Eq -- "$rx" "$plan_oracle"; then
          extra_reasons+=("no_plan_regex:${rx}")
        fi
      done
      IFS="$old_ifs"
    fi
  fi

  # Apply exit code must be 0 for verdict to pass.
  if [[ "$MODE" == "apply" && $rc -ne 0 ]]; then
    extra_reasons+=("apply_exit:$rc")
  fi

  # EVAL-B71-CASESCOPE1: recompute declared scalars from the exact checkout
  # and bind them to an explicit answer surface. The receipt preserves command
  # and data-scope provenance; no value or case identity enters product code.
  if [[ -n "$EXPECT_DYNAMIC_SCALARS" ]]; then
    local dynamic_scalar_reason
    while IFS= read -r dynamic_scalar_reason; do
      [[ -z "$dynamic_scalar_reason" ]] && continue
      extra_reasons+=("$dynamic_scalar_reason")
    done < <(
      eval_dynamic_scalar_reasons "$cleaned" "$principal_cleaned" "$primary_cleaned" \
        "$oracle_repo_root" "$OUTDIR/run-$i.dynamic-scalars.tsv" "$MODE"
    )
  fi

  if [[ -n "$EXPECT_OPERATION_TERMINAL_STATUS$EXPECT_OPERATION_MATERIAL_COVERAGE_STATUS$EXPECT_OPERATION_COVERAGE_REF_REGEX$EXPECT_OPERATION_COVERAGE_SOURCE_REGEX" ]]; then
    local operation_terminal_reason
    while IFS= read -r operation_terminal_reason; do
      [[ -z "$operation_terminal_reason" ]] && continue
      extra_reasons+=("$operation_terminal_reason")
    done < <(
      eval_operation_terminal_reasons "$log" "$OUTDIR/run-$i.operation-terminal.tsv"
    )
  fi

  # Typed diagram coverage is minted only after the production participant
  # incidence/unproven-boundary and whole-relation-scope validators accept the
  # final document. This eval oracle therefore does not infer coverage from
  # answer prose, Mermaid labels, or an arbitrary incident-node count.
  if [[ -n "$EXPECT_TYPED_DIAGRAM_PARTICIPANT_COVERAGE" ]]; then
    local diagram_participant_reason
    while IFS= read -r diagram_participant_reason; do
      [[ -z "$diagram_participant_reason" ]] && continue
      extra_reasons+=("$diagram_participant_reason")
    done < <(
      eval_diagram_participant_coverage_reasons "$log" "$OUTDIR/run-$i.diagram-participant-coverage.tsv"
    )
  fi

  local metrics_file="$OUTDIR/run-$i.metrics.txt"
  if [[ -n "$EXPECT_TRACE_FINAL_PROJECTION_BLOCKS" ]]; then
    local actual_projection_blocks
    actual_projection_blocks="$(eval_metric_int_field "$metrics_file" trace_query_final_projection_blocks)"
    if ! [[ "$EXPECT_TRACE_FINAL_PROJECTION_BLOCKS" =~ ^[0-9]+$ ]]; then
      extra_reasons+=("invalid_expected_trace_final_projection_blocks:$EXPECT_TRACE_FINAL_PROJECTION_BLOCKS")
    elif [[ "$actual_projection_blocks" -ne "$EXPECT_TRACE_FINAL_PROJECTION_BLOCKS" ]]; then
      extra_reasons+=("trace_final_projection_blocks:${actual_projection_blocks}_want_${EXPECT_TRACE_FINAL_PROJECTION_BLOCKS}")
    fi
  fi
  local budget_reason
  while IFS= read -r budget_reason; do
    [[ -z "$budget_reason" ]] && continue
    extra_reasons+=("$budget_reason")
  done < <(
    eval_metric_budget_reasons "$metrics_file" \
      wall_seconds "$MAX_WALL_SECONDS" \
      explorer_iters "$MAX_EXPLORER_ITERS" \
      midloop_inject "$MAX_MIDLOOP_INJECT" \
      tool_read_file "$MAX_TOOL_READ_FILE" \
      tool_list_files "$MAX_TOOL_LIST_FILES" \
      max_context_tokens_est "$MAX_CONTEXT_TOKENS_EST" \
      max_context_window_pct "$MAX_CONTEXT_WINDOW_PCT" \
      transient_retry_checkpoints "$MAX_TRANSIENT_RETRY_CHECKPOINTS" \
      mermaid_source_repair_applied "$MAX_MERMAID_SOURCE_REPAIR_APPLIED" \
      tool_history_prunes "$MAX_TOOL_HISTORY_PRUNES" \
      unavailable_tool_attempts "$MAX_UNAVAILABLE_TOOL_ATTEMPTS" \
      answer_contract_advisories "$MAX_ANSWER_CONTRACT_ADVISORIES" \
      finalizer_rejects "$MAX_FINALIZER_REJECTS" \
      investigation_complete_rejects "$MAX_INVESTIGATION_COMPLETE_REJECTS" \
      pipeline_dispatches "$MAX_PIPELINE_DISPATCHES"
  )

  local provider_blocked
  provider_blocked="$(eval_detect_provider_blocked "$log")"
  if [[ -n "$provider_blocked" ]]; then
    printf 'BLOCKED_PROVIDER %s\n' "$provider_blocked" >"$verdict"
    echo "run $i: $(cat "$verdict")" >&2
    return
  fi

  # Optional hidden quality assertions over control-plane logs. These are for
  # eval harness integrity, not product routing: case authors can require that
  # a scenario exercised a typed subsystem (for example the operation runner)
  # instead of merely producing answer text that happens to match.
  local tool_result_reason
  while IFS= read -r tool_result_reason; do
    [[ -z "$tool_result_reason" ]] || extra_reasons+=("$tool_result_reason")
  done < <(eval_successful_tool_result_reasons "$log" "$EXPECT_SUCCESSFUL_TOOL_RESULTS")
  if [[ -n "${EXPECT_LOG_MATCHES_REGEX:-}" ]]; then
    if [[ -z "$log" || ! -f "$log" ]]; then
      extra_reasons+=("log_missing")
    else
      old_ifs="$IFS"
      IFS=$'\n'
      for rx in $EXPECT_LOG_MATCHES_REGEX; do
        [[ -z "$rx" ]] && continue
        if ! LC_ALL=C grep -aEq -- "$rx" "$log"; then
          extra_reasons+=("no_log_regex:${rx}")
        fi
      done
      IFS="$old_ifs"
    fi
  fi
  if [[ -n "${EXPECT_LOG_NOT_MATCHES_REGEX:-}" && -n "$log" && -f "$log" ]]; then
    old_ifs="$IFS"
    IFS=$'\n'
    for rx in $EXPECT_LOG_NOT_MATCHES_REGEX; do
      [[ -z "$rx" ]] && continue
      if LC_ALL=C grep -aEq -- "$rx" "$log"; then
        extra_reasons+=("banned_log_regex:${rx}")
      fi
    done
    IFS="$old_ifs"
  fi

  if [[ "$MODE" == "apply" && -n "$POST_APPLY_FILES" ]]; then
    write_post_apply_scope_verdict "$verdict" "$apply_source" "$i" "${extra_reasons[@]:+${extra_reasons[@]}}"
  else
    write_verdict "$verdict" "$cleaned" "${extra_reasons[@]:+${extra_reasons[@]}}"
  fi
  echo "run $i: $(cat "$verdict")" >&2
}

for i in $(seq 1 "$N"); do
  run_one "$i"
done

# Aggregate.
SUMMARY="$OUTDIR/summary.md"
{
  echo "# Eval results — $ID"
  echo
  echo "- case: \`$NAME\`"
  echo "- question: \`$QUESTION\`"
  echo "- runs: $N"
  echo "- timestamp: $TS"
  echo
  echo "## Verdicts"
  echo
  echo "| run | result | wall(s) | reasons |"
  echo "|----:|--------|--------:|---------|"
  pass_count=0
  blocked_count=0
  for i in $(seq 1 "$N"); do
    v="$(cat "$OUTDIR/run-$i.verdict")"
    w="$(cat "$OUTDIR/run-$i.wall" 2>/dev/null || echo '—')"
    if [[ "$v" == "PASS" ]]; then
      pass_count=$((pass_count + 1))
      echo "| $i | PASS | $w | — |"
    elif [[ "$v" == BLOCKED_PROVIDER* ]]; then
      blocked_count=$((blocked_count + 1))
      reason="${v#BLOCKED_PROVIDER }"
      echo "| $i | BLOCKED_PROVIDER | $w | $reason |"
    else
      reason="${v#FAIL }"
      echo "| $i | FAIL | $w | $reason |"
    fi
  done
  echo
  echo "**pass rate: $pass_count / $N**"
  if [[ "$blocked_count" -gt 0 ]]; then
    echo
    echo "**provider-blocked: $blocked_count / $N**"
  fi
  echo

  # Write-mode plan artifact summary. Extracts Kind / Path / Patch-len
  # per ChangeUnit from plan.json — the primary diagnostic for
  # answering "did the LLM emit kind=patch end-to-end?". Omitted for
  # read-mode cases (no plan files produced).
  #
  # EVALGUARD 件5 (2026-07-19): one row PER ARCHIVED GENERATION. The apply
  # step mirrors the live plan back over run-N.plan.json across replan
  # rounds, so the table reads the immutable per-step archives instead:
  # plan-1 = the plan-step original, plan-2 = the post-apply live-plan
  # mirror (only written when it differs). Commandless apply instead follows
  # the actual plan bound by this run's write-apply receipt, never a time scan.
  if [[ -n "$MODE" && "$MODE" != "read" ]]; then
    summary_plan_paths=()
    summary_source_paths=()
    for i in $(seq 1 "$N"); do
      summary_plan_paths[$i]=""
      summary_source_paths[$i]=""
      if [[ "$MODE" == "apply" ]]; then
        summary_scratch="$OUTDIR/run-$i.repo"
        if [[ -n "$MULTIREPO" ]]; then
          summary_scratch="$OUTDIR/run-$i.parent/$MULTIREPO_WRITE_ROOT"
        fi
        summary_artifacts="$(python3 "$ROOT/eval/write_summary_receipts.py" resolve \
          --outdir "$OUTDIR" --scratch "$summary_scratch" --run-id "$i")"
        summary_plan_paths[$i]="$(printf '%s\n' "$summary_artifacts" | sed -n '1p')"
        summary_source_paths[$i]="$(printf '%s\n' "$summary_artifacts" | sed -n '2p')"
      elif [[ -f "$OUTDIR/run-$i.plan.json" ]]; then
        summary_plan_paths[$i]="$OUTDIR/run-$i.plan.json"
      fi
    done
    echo "## Plan artifacts"
    echo
    echo "(step: plan-1 = plan-step original; plan-2 = post-apply live-plan mirror, present when apply changed the plan file — replan generations and/or apply stamps such as applied_commit_sha/approval)"
    echo
    echo "| run | step | plan written | changes | kinds | paths |"
    echo "|----:|:-----|:-------------|--------:|:------|:------|"
    for i in $(seq 1 "$N"); do
      plan_gen_paths=()
      for gen in "$OUTDIR/run-$i.plan-1.json" "$OUTDIR/run-$i.plan-2.json"; do
        if [[ -f "$gen" ]]; then
          plan_gen_paths+=("$gen")
        fi
      done
      if [[ ${#plan_gen_paths[@]} -eq 0 && -n "${summary_plan_paths[$i]}" ]]; then
        plan_gen_paths=("${summary_plan_paths[$i]}")
      fi
      if [[ ${#plan_gen_paths[@]} -eq 0 ]]; then
        if [[ "$MODE" == "apply" ]]; then
          echo "| $i | — | unavailable (receipt missing or invalid) | — | — | — |"
        else
          echo "| $i | — | no | — | — | — |"
        fi
        continue
      fi
      for plan_path in "${plan_gen_paths[@]}"; do
        step="$(basename "$plan_path")"
        step="${step#run-$i.}"
        step="${step%.json}"
        # Count/list ONLY the top-level changes[] entries. A bare grep
        # over the whole plan JSON also tallies nested edits[].kind,
        # write_analysis_ir.request.task.kind, and approval.reasons[].path,
        # inflating every patch-style plan's summary row.
        plan_shape="$(python3 - "$plan_path" <<'PYEOF' 2>/dev/null
import json, sys
try:
    plan = json.load(open(sys.argv[1]))
except Exception:
    print("0\t\t")
    raise SystemExit
changes = plan.get("changes") or []
kinds = ",".join(str(c.get("kind", "")) for c in changes if isinstance(c, dict))
paths = ",".join(str(c.get("path", "")) for c in changes if isinstance(c, dict))
print(f"{len(changes)}\t{kinds}\t{paths}")
PYEOF
)"
        change_count="$(cut -f1 <<<"$plan_shape")"
        kinds="$(cut -f2 <<<"$plan_shape")"
        kinds="${kinds:-—}"
        paths="$(cut -f3 <<<"$plan_shape")"
        paths="${paths:-—}"
        # Collapse overly-long path lists (table readability).
        if [[ ${#paths} -gt 60 ]]; then paths="${paths:0:57}…"; fi
        echo "| $i | $step | yes | $change_count | $kinds | $paths |"
      done
    done
    echo
    if [[ "$MODE" == "apply" ]]; then
      # Read the already-materialized product bound by the run receipt. A
      # summary must not replay materialization or fall back to scratch bytes.
      # The first-20-line preview stays for continuity, then matched
      # oracle lines / applied diff / command provenance make late-file
      # changes diagnosable without opening every run artifact.
      if [[ -n "$POST_APPLY_FILE$POST_APPLY_FILES" ]]; then
        summary_scope_files=("$POST_APPLY_FILE")
        if [[ -n "$POST_APPLY_FILES" ]]; then
          summary_scope_files=("${POST_APPLY_SCOPE_FILES[@]}")
          echo "## Post-apply oracle scope"
          echo
          echo "Every declared file must independently satisfy the same EXPECT checks; results are recorded in run-N.post-apply-scopes.tsv."
          echo
        fi
        summary_scope_index=0
        for summary_path in "${summary_scope_files[@]}"; do
          summary_scope_index=$((summary_scope_index + 1))
          echo "## Post-apply file — \`$summary_path\` (first 20 lines, from existing materialized product)"
          echo
          for i in $(seq 1 "$N"); do
            echo "### run $i"
            echo
            if [[ -n "$POST_APPLY_FILES" ]]; then
              summary_scope_verdict="$OUTDIR/run-$i.post-apply-$summary_scope_index.verdict"
              if [[ -f "$summary_scope_verdict" ]]; then
                printf '**Scoped oracle verdict:** %s\n\n' "$(cat "$summary_scope_verdict")"
              else
                echo "**Scoped oracle verdict:** unavailable (receipt missing)"
                echo
              fi
            fi
            plan_path="${summary_plan_paths[$i]}"
            summary_scratch="$OUTDIR/run-$i.repo"
            if [[ -n "$MULTIREPO" ]]; then
              summary_scratch="$OUTDIR/run-$i.parent/$MULTIREPO_WRITE_ROOT"
            fi
            summary_source="${summary_source_paths[$i]}"
            src=""
            if [[ -n "$summary_source" ]]; then
              src="$(eval_post_apply_scope_source_file "$summary_source" "$summary_path")" || src=""
            fi
            if [[ -n "$src" ]]; then
              echo '```'
              head -20 "$src"
              echo '```'
              if [[ -n "$EXPECT_MATCHES_REGEX" ]]; then
                matches="$(eval_print_regex_matching_lines "$src" "$EXPECT_MATCHES_REGEX" 12 || true)"
                if [[ -n "$matches" ]]; then
                  echo
                  echo "**Matched oracle lines**"
                  echo
                  echo '```'
                  printf '%s\n' "$matches"
                  echo '```'
                fi
              fi
            else
              echo "_(scoped file unavailable in delivered source; see the run verdict)_"
            fi
            diff_hunk="$(eval_print_applied_diff_hunk "$plan_path" "$summary_scratch" "$summary_path" 80 || true)"
            if [[ -n "$diff_hunk" ]]; then
              echo
              echo "**Applied diff hunk**"
              echo
              echo '```diff'
              printf '%s\n' "$diff_hunk"
              echo '```'
            fi
            commands="$(eval_print_write_report_commands "$plan_path" "$OUTDIR" "$summary_scratch" "$OUTDIR/run-$i.write-apply.json" || true)"
            if [[ -n "$commands" ]]; then
              echo
              echo "**Post-apply verify commands**"
              echo
              echo '```text'
              printf '%s\n' "$commands"
              echo '```'
            fi
            echo
          done
        done
      fi
    fi
  fi

  echo "## Mechanism trace metrics"
  echo
  echo "| metric | $(seq 1 "$N" | sed 's|^|run |' | tr '\n' '|' | sed 's/|$//') | median |"
  echo "|--------|$(printf '%.0s---|' $(seq 1 "$N"))------|"
  # B6-F5 added per-agent LLM-turn counters (analyzer / explorer /
  # extractor / finalizer iters). R5.1 (post_shape_residual_audit
  # 2026-05-04): write_metrics writes them to run-N.metrics.txt;
  # aggregate them into the summary table so they show up next to
  # the legacy 12 mechanism counters with median.
  metric_keys="data_rounds data_repair_rounds data_record_count data_action_failed data_answer_len tool_read_file tool_repo_map tool_list_files tool_trace_query trace_query_dimension_families trace_query_root_cause_views trace_query_wakeup_views trace_query_blocking_views trace_query_timeline_views trace_query_resource_views trace_query_windowed_calls trace_query_pid_filtered_calls trace_query_thread_filtered_calls trace_query_target_inherited trace_query_final_projection_blocks runtime_prestage_dispatches log_triage_dispatches perf_triage_dispatches emit_log_triage_calls emit_perf_trace_calls tool_mcp_read_resource repeated_mcp_resource_reads mcp_tool_calls source_inventory_lens repo_lens_discovery_hints transient_retry_checkpoints unavailable_tool_attempts checkpoint_continuation_broad_hint closure_only_repeated mermaid_source_repair_applied answer_contract_violations answer_contract_strict_violations answer_contract_advisories answer_contract_first_pass_strict_violations answer_contract_final_strict_violations answer_contract_auto_repaired_strict_violations answer_contract_lane_block_kind_violations answer_contract_lane_block_kind_strict_violations answer_contract_lane_block_kind_advisories answer_contract_lane_block_kind_first_pass_strict_violations answer_contract_lane_block_kind_final_strict_violations answer_contract_lane_block_kind_auto_repaired_strict_violations repair_debt_checkpoints repair_debt_close_ready_filters repair_debt_principal_blocking_max repair_debt_surgical_grounding_max repair_debt_advisory_max tool_history_prunes max_context_tokens_est max_context_window max_context_window_pct concrete_values synthesis_runs function_boundary_push enumeration_push focus_warning t11_gate_skip t11_gate_run dataflow_intent_lookup dataflow_intent_propagate midloop_inject analyze_refine_dispatches read_loop_add_proof_selected read_loop_add_proof_consumed parallel_sibling_skips mixed_origin_autocomplete_blocks finalizer_rejects finalizer_rewrites answer_chain_lines analyzer_iters explorer_iters extractor_iters finalizer_iters analyzer_dispatches explorer_dispatches extractor_dispatches finalizer_dispatches pipeline_dispatches completion_lane_fired investigation_complete_calls investigation_complete_rejects investigation_complete_accepted investigation_complete_downgraded repair_plan_lines repair_exec_lines repair_exec_promote repair_exec_failloud semantic_quality_dispatches semantic_quality_concerns ai_style_hits strict_decode_remap_events strict_decode_carrier_events strict_decode_element_shape_events answer_document_blocks_string_recovery_events investigation_aggregate_facts_string_recovery_events"
  for key in $metric_keys; do
    row="| $key |"
    vals=()
    for i in $(seq 1 "$N"); do
      v=$(grep "^$key=" "$OUTDIR/run-$i.metrics.txt" 2>/dev/null | cut -d= -f2 || echo "")
      v="${v:-0}"
      vals+=("$v")
      row+=" $v |"
    done
    # Median (sorted middle).
    median=$(printf '%s\n' "${vals[@]}" | sort -n | awk -v n="$N" 'NR==int((n+1)/2){print; exit}')
    row+=" $median |"
    echo "$row"
  done
  echo

  echo "## Runtime authority path audit"
  echo
  echo "| run | attachment | authority_path | log_triage | perf_triage | trace_query | emit_log | emit_perf |"
  echo "|----:|------------|----------------|-----------:|------------:|------------:|---------:|----------:|"
  runtime_rows=0
  for i in $(seq 1 "$N"); do
    metrics_file="$OUTDIR/run-$i.metrics.txt"
    attachment="$(eval_metric_field "$metrics_file" runtime_artifact_attached)"
    authority_path="$(eval_metric_field "$metrics_file" runtime_authority_path)"
    if [[ "$attachment" == "-" || "$attachment" == "none" ]]; then
      continue
    fi
    runtime_rows=$((runtime_rows + 1))
    echo "| $i | $attachment | $authority_path | $(eval_metric_field "$metrics_file" log_triage_dispatches) | $(eval_metric_field "$metrics_file" perf_triage_dispatches) | $(eval_metric_field "$metrics_file" tool_trace_query) | $(eval_metric_field "$metrics_file" emit_log_triage_calls) | $(eval_metric_field "$metrics_file" emit_perf_trace_calls) |"
  done
  if [[ "$runtime_rows" -eq 0 ]]; then
    echo "| — | none | — | 0 | 0 | 0 | 0 | 0 |"
  fi
  echo

  echo "## Trace query coverage audit"
  echo
  echo "| run | dimensions | root | wakeup | blocking | timeline | resource | windowed | pid | thread | inherited | final_projection |"
  echo "|----:|-----------:|-----:|-------:|---------:|---------:|---------:|---------:|----:|-------:|----------:|-----------------:|"
  trace_rows=0
  for i in $(seq 1 "$N"); do
    metrics_file="$OUTDIR/run-$i.metrics.txt"
    trace_calls="$(eval_metric_int_field "$metrics_file" tool_trace_query)"
    final_projection="$(eval_metric_int_field "$metrics_file" trace_query_final_projection_blocks)"
    if [[ "$trace_calls" -eq 0 && "$final_projection" -eq 0 ]]; then
      continue
    fi
    trace_rows=$((trace_rows + 1))
    echo "| $i | $(eval_metric_field "$metrics_file" trace_query_dimension_families) | $(eval_metric_field "$metrics_file" trace_query_root_cause_views) | $(eval_metric_field "$metrics_file" trace_query_wakeup_views) | $(eval_metric_field "$metrics_file" trace_query_blocking_views) | $(eval_metric_field "$metrics_file" trace_query_timeline_views) | $(eval_metric_field "$metrics_file" trace_query_resource_views) | $(eval_metric_field "$metrics_file" trace_query_windowed_calls) | $(eval_metric_field "$metrics_file" trace_query_pid_filtered_calls) | $(eval_metric_field "$metrics_file" trace_query_thread_filtered_calls) | $(eval_metric_field "$metrics_file" trace_query_target_inherited) | $(eval_metric_field "$metrics_file" trace_query_final_projection_blocks) |"
  done
  if [[ "$trace_rows" -eq 0 ]]; then
    echo "| — | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |"
  fi
  echo

  echo "## Efficiency advisories"
  echo
  echo "| run | advisory | detail |"
  echo "|----:|----------|--------|"
  advisory_count=0
  for i in $(seq 1 "$N"); do
    metrics_file="$OUTDIR/run-$i.metrics.txt"
    repeated_mcp=$(grep "^repeated_mcp_resource_reads=" "$OUTDIR/run-$i.metrics.txt" 2>/dev/null | cut -d= -f2 || echo 0)
    mcp_tools=$(grep "^mcp_tool_calls=" "$OUTDIR/run-$i.metrics.txt" 2>/dev/null | cut -d= -f2 || echo 0)
    mcp_resources=$(grep "^tool_mcp_read_resource=" "$OUTDIR/run-$i.metrics.txt" 2>/dev/null | cut -d= -f2 || echo 0)
    source_reads=$(grep "^tool_read_file=" "$OUTDIR/run-$i.metrics.txt" 2>/dev/null | cut -d= -f2 || echo 0)
    repeated_mcp="${repeated_mcp:-0}"
    mcp_tools="${mcp_tools:-0}"
    mcp_resources="${mcp_resources:-0}"
    source_reads="${source_reads:-0}"
    if [[ "$repeated_mcp" -gt 0 ]]; then
      advisory_count=$((advisory_count + 1))
      echo "| $i | repeated_mcp_resource_reads | repeated=$repeated_mcp |"
    fi
    if [[ "$mcp_tools" -gt 2 ]]; then
      advisory_count=$((advisory_count + 1))
      echo "| $i | high_mcp_tool_calls | calls=$mcp_tools |"
    fi
    if [[ "$mcp_resources" -gt 0 && "$source_reads" -gt 0 ]]; then
      advisory_count=$((advisory_count + 1))
      echo "| $i | mixed_mcp_and_source_reads | mcp_resources=$mcp_resources source_reads=$source_reads |"
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" high_wall_seconds wall_seconds "$ADVISORY_MAX_WALL_SECONDS"; then
      advisory_count=$((advisory_count + 1))
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" high_explorer_iters explorer_iters "$ADVISORY_MAX_EXPLORER_ITERS"; then
      advisory_count=$((advisory_count + 1))
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" repeated_midloop_inject midloop_inject "$ADVISORY_MAX_MIDLOOP_INJECT"; then
      advisory_count=$((advisory_count + 1))
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" high_source_reads tool_read_file "$ADVISORY_MAX_TOOL_READ_FILE"; then
      advisory_count=$((advisory_count + 1))
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" high_list_files tool_list_files "$ADVISORY_MAX_TOOL_LIST_FILES"; then
      advisory_count=$((advisory_count + 1))
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" high_context_tokens max_context_tokens_est "$ADVISORY_MAX_CONTEXT_TOKENS_EST"; then
      advisory_count=$((advisory_count + 1))
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" high_context_window_pct max_context_window_pct "$ADVISORY_MAX_CONTEXT_WINDOW_PCT"; then
      advisory_count=$((advisory_count + 1))
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" transient_retry_checkpoint transient_retry_checkpoints "$ADVISORY_MAX_TRANSIENT_RETRY_CHECKPOINTS"; then
      advisory_count=$((advisory_count + 1))
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" mermaid_source_repair_churn mermaid_source_repair_applied "$ADVISORY_MAX_MERMAID_SOURCE_REPAIR_APPLIED"; then
      advisory_count=$((advisory_count + 1))
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" tool_history_pruned tool_history_prunes "$ADVISORY_MAX_TOOL_HISTORY_PRUNES"; then
      advisory_count=$((advisory_count + 1))
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" unavailable_tool_attempts unavailable_tool_attempts "$ADVISORY_MAX_UNAVAILABLE_TOOL_ATTEMPTS"; then
      advisory_count=$((advisory_count + 1))
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" answer_contract_advisory_churn answer_contract_advisories "$ADVISORY_MAX_ANSWER_CONTRACT_ADVISORIES"; then
      advisory_count=$((advisory_count + 1))
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" finalizer_reject_churn finalizer_rejects "$ADVISORY_MAX_FINALIZER_REJECTS"; then
      advisory_count=$((advisory_count + 1))
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" investigation_complete_reject_churn investigation_complete_rejects "$ADVISORY_MAX_INVESTIGATION_COMPLETE_REJECTS"; then
      advisory_count=$((advisory_count + 1))
    fi
    if eval_print_efficiency_advisory_row "$metrics_file" "$i" high_pipeline_dispatches pipeline_dispatches "$ADVISORY_MAX_PIPELINE_DISPATCHES"; then
      advisory_count=$((advisory_count + 1))
    fi
  done
  if [[ "$advisory_count" -eq 0 ]]; then
    echo "| — | none | — |"
  fi
  echo
} >"$SUMMARY"

echo >&2
echo "summary written: $SUMMARY" >&2
cat "$SUMMARY"
