"""Bind one commandless eval to its own durable workflow. Never scan blob inputs."""

import hashlib
import json
from pathlib import Path
import re
import sys

from write_plan_oracle import InvalidDelivery, identifier, load, require


def regular(path):
    require(path.is_file() and path.resolve() == path, "non_local_artifact")
    return load(path)[0]


def runtime_root(out, run, repo):
    require(re.fullmatch(r"[1-9][0-9]*", run), "invalid_run")
    seed = regular(out / f"run-{run}.delivery-seed.json")
    require(seed.get("schema_version") == 1 and seed.get("repo_root") == str(repo), "foreign_seed")
    root = out / f"run-{run}.repo"
    if repo != root:
        root = out / f"run-{run}.parent"
        require(repo.parent == root, "foreign_scratch")
    return root / ".codrax/plans"


def report_reference(wf, batch, pid):
    # Mirror workflowReportOwningBatch / selectedWorkflowReportAttempt.
    # A cumulative review can reference the plan in an attempt without
    # owning it; its review report does not replace the plan's verification.
    owner = batch if batch.get("plan_id") == pid else next(
        (b for b in reversed(wf["batches"]) if b.get("plan_id") == pid), {})
    return owner.get("verify_ref") or next(
        (attempt.get("report_id") or "" for attempt in reversed(owner.get("attempts", []))
         if attempt.get("kind") == "verify" and attempt.get("plan_id") == pid), "")


def select(out, run, repo):
    root = runtime_root(out, run, repo)
    workflows = list((root / "workflows").glob("*.json"))
    require(len(workflows) == 1, "workflow_missing_or_ambiguous")
    path = workflows[0]
    wf = regular(path)
    wid = identifier(wf.get("run_id"))
    require(path.name == wid + ".json", "workflow_identity_mismatch")
    active = identifier(wf.get("active_batch_id"))
    batches = [b for b in wf["batches"] if b["id"] == active]
    require(len(batches) == 1, "active_batch_missing_or_ambiguous")
    batch = batches[0]
    # An unfinished retry may not have copied the ID back to its batch yet.
    # Never borrow a plan from a different (possibly successful) batch.
    pid = batch.get("plan_id") or next((a["plan_id"] for a in reversed(batch.get("attempts", []))
                                         if a.get("plan_id")), None)
    require(pid, "active_plan_missing")
    pid = identifier(pid)
    final_path = root / (pid + ".final.json")
    final = regular(final_path)
    require(final["kind"] == "final_report" and final["run_id"] == wid and
            final["active_batch_id"] == active and final["run_status"] == wf["status"] and
            final["plan"]["id"] == pid, "final_identity_mismatch")
    artifacts = final["artifacts"]
    plan_path = root / (pid + ".json")
    require(Path(artifacts["workflow_path"]).resolve() == path and
            Path(artifacts["plan_path"]).resolve() == plan_path, "artifact_identity_mismatch")
    plan = regular(plan_path)
    require(plan.get("id") == pid and "changes" in plan and
            (plan["changes"] is None or isinstance(plan["changes"], list)), "invalid_plan")
    result = {"status": "resolved", "run_id": wid, "active_batch_id": active,
              "plan_id": pid, "plan_path": str(plan_path), "final_path": str(final_path)}
    # A written plan is not proof of verification. Do not replace the exact
    # attempt with the mutable <plan>.report.json, even for the same plan ID.
    ref = report_reference(wf, batch, pid)
    match = re.fullmatch(re.escape(pid) + r"\.([0-9a-f]{64})\.report\.json", ref)
    if match and final.get("verification", {}).get("report_id") == ref:
        report = root / ref
        if (artifacts.get("report_path") and Path(artifacts["report_path"]).resolve() == report
                and report.is_file() and not report.is_symlink()
                and hashlib.sha256(report.read_bytes()).hexdigest() == match[1]
                and regular(report).get("plan_id") == pid):
            result["report_path"] = str(report)
    return result


def main(outdir, run, scratch):
    out = Path(outdir).resolve()
    require(re.fullmatch(r"[1-9][0-9]*", run), "invalid_run")
    try:
        result = select(out, run, Path(scratch).resolve())
    except (InvalidDelivery, OSError, KeyError, ValueError, TypeError, AttributeError, RuntimeError) as exc:
        result = {"status": "unavailable", "reason": str(exc) if isinstance(exc, InvalidDelivery)
                  else "invalid_workflow_artifact"}
    with (out / f"run-{run}.commandless.json").open("x", encoding="utf-8") as stream:
        json.dump(result, stream, indent=2)
        stream.write("\n")


if __name__ == "__main__":
    main(*sys.argv[1:])
