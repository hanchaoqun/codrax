"""Exercise the public commandless handoff without a model or a timestamp tie-break."""

import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
import unittest

from write_plan_oracle import load


def put(path, value):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value))


class Commandless(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.out = Path(tmp.name).resolve()
        self.repo = self.out / "run-1.repo"
        self.root = self.repo / ".codrax/plans"
        self.wf = self.root / "workflows/wf-1.json"
        self.plan = self.root / "plan-2.json"
        self.final = self.root / "plan-2.final.json"
        self.receipt = self.out / "run-1.commandless.json"
        put(self.out / "run-1.delivery-seed.json", {"repo_root": str(self.repo), "schema_version": 1})
        self.old = {"id": "batch-1", "plan_id": "plan-1"}
        put(self.root / "plan-1.json", {"id": "plan-1", "summary": "old", "changes": [{}]})
        self.batch = {"id": "validation", "plan_id": "plan-2"}
        self.workflow = {"run_id": "wf-1", "status": "complete", "active_batch_id": "validation",
                         "batches": [self.old, self.batch]}
        raw = b'{"plan_id":"plan-2","passed":true,"channel":"post_apply_verify"}'
        self.report = self.root / ("plan-2." + hashlib.sha256(raw).hexdigest() + ".report.json")
        self.report.write_bytes(raw)
        self.batch["verify_ref"] = self.report.name
        self.terminal = {"kind": "final_report", "run_id": "wf-1", "run_status": "complete",
                         "active_batch_id": "validation", "plan": {"id": "plan-2"},
                         "verification": {"report_id": self.report.name},
                         "artifacts": {"workflow_path": str(self.wf), "plan_path": str(self.plan),
                                       "report_path": str(self.report)}}
        put(self.wf, self.workflow)
        put(self.final, self.terminal)
        put(self.plan, {"id": "plan-2", "changes": None, "persistence_kind": "proof_probe_only"})
        put(self.root / "plan-2.report.json", {"plan_id": "plan-2", "passed": False})
        put(self.root.parent / "blob/rejected.json", {"changes": [{"id": "probe"}], "summary": "rejected"})
        put(self.out / "run-2.plan.json", {"changes": [{}], "id": "plan-foreign", "summary": "foreign"})

    def select(self):
        script = Path(__file__).with_name("write_commandless.py")
        result = subprocess.run(["python3", "-B", str(script), str(self.out), "1", str(self.repo)],
                                text=True, capture_output=True, timeout=10)
        self.assertTrue(self.receipt.is_file(), result.stderr)
        return load(self.receipt)[0]

    def test_only_active_followup_and_exact_report(self):
        chosen = self.select()
        self.assertEqual(chosen["plan_path"], str(self.plan))
        self.assertEqual(chosen["report_path"], str(self.report))
        self.assertEqual(chosen["final_path"], str(self.final))

    def test_no_plan_cannot_fall_back_to_blob_or_previous_batch(self):
        self.batch.clear()
        self.batch.update(id="validation", attempts=[])
        put(self.wf, self.workflow)
        self.assertNotIn("plan_path", self.select())

    def test_retry_is_local_to_the_active_batch(self):
        del self.batch["plan_id"]
        self.batch["attempts"] = [{"plan_id": "plan-1"}, {"plan_id": "plan-2"}, {}]
        put(self.wf, self.workflow)
        self.assertEqual(self.select()["plan_id"], "plan-2")

    def test_parent_runtime_but_child_delivery(self):
        parent = self.out / "run-1.parent"
        self.repo.rename(parent)
        self.repo = parent / "child"
        self.repo.mkdir()
        put(self.out / "run-1.delivery-seed.json", {"repo_root": str(self.repo), "schema_version": 1})
        self.terminal["artifacts"] = {key: value.replace("run-1.repo", "run-1.parent")
                                      for key, value in self.terminal["artifacts"].items()}
        put(parent / ".codrax/plans/plan-2.final.json", self.terminal)
        self.assertEqual(self.select()["plan_path"], str(parent / ".codrax/plans/plan-2.json"))

    def test_cumulative_review_uses_final_plan_owner_not_review_report(self):
        self.workflow["batches"].append({"id": "review", "verify_ref": "review-only",
                                          "attempts": [{"plan_id": "plan-2"}]})
        self.workflow["active_batch_id"] = self.terminal["active_batch_id"] = "review"
        self.terminal["verification"] = {"report_id": self.report.name}
        put(self.wf, self.workflow)
        put(self.final, self.terminal)
        self.assertEqual(self.select()["report_path"], str(self.report))

    def test_conflicting_report_id_never_certifies_the_same_plan(self):
        self.terminal["verification"] = {"report_id": "other-attempt"}
        put(self.final, self.terminal)
        self.assertNotIn("report_path", self.select())

    def test_symlink_plan_does_not_grant_identity(self):
        foreign = self.out / "plan-2.json"
        self.plan.rename(foreign)
        self.plan.symlink_to(foreign)
        self.assertNotIn("plan_path", self.select())

    def test_retained_plan_without_a_report_is_not_verification(self):
        self.batch.pop("verify_ref")
        put(self.wf, self.workflow)
        chosen = self.select()
        self.assertEqual(chosen["plan_id"], "plan-2")
        self.assertNotIn("report_path", chosen)

    def test_report_byte_mismatch_never_falls_back_to_current(self):
        self.report.write_bytes(self.report.read_bytes() + b" ")
        chosen = self.select()
        self.assertFalse(chosen.get("report_path"))

    def test_stale_final(self):
        self.terminal["run_id"] = "wf-old"
        put(self.final, self.terminal)
        self.assertNotIn("plan_path", self.select())

    def test_ambiguous_workflow(self):
        put(self.wf.parent / "wf-other.json", self.workflow)
        self.assertNotIn("plan_path", self.select())

    def test_duplicate_top_level_identity(self):
        self.plan.write_text('{"id":"plan-1","id":"plan-2","changes":[]}')
        self.assertNotIn("plan_path", self.select())


if __name__ == "__main__":
    unittest.main()
