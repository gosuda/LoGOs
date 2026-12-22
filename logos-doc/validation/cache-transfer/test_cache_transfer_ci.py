"""Archive, Go action graph and matched-run regression cases for issue #443."""

import io
import json
import os
import subprocess
import tarfile
import tempfile
import unittest
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from cache_transfer_ci import (
    action_counts,
    break_even,
    cache_actions,
    pack_cache,
    summarize,
    unpack_cache,
    write_json,
)


def make_invalid_archive(archive: Path, name: str) -> None:
    with tarfile.open(archive, "w:gz") as packed:
        member = tarfile.TarInfo(name)
        if name.endswith("link"):
            member.type = tarfile.SYMTYPE
            member.linkname = "../../../escape"
        else:
            member.size = 1
        packed.addfile(member, io.BytesIO(b"x"))


class ArchiveTest(unittest.TestCase):
    def test_setup_layout_preserves_payload_and_counts_compressed_bytes(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            home = root / "home with spaces"
            cache = home / ".cache/go-build"
            cache.mkdir(parents=True)
            data = b"a" * 65536
            (cache / "entry").write_bytes(data)
            archive = root / "cache.tgz"
            stats = pack_cache(home, cache, archive)
            assert stats is not None
            self.assertEqual(stats["bytes"], len(archive.read_bytes()))
            self.assertLess(stats["bytes"], len(data))
            with tarfile.open(archive) as packed:
                self.assertIn(".cache/go-build/entry", packed.getnames())
            restored, extract = unpack_cache(archive, root / "fresh")
            self.assertEqual(restored, root / "fresh/.cache/go-build")
            self.assertEqual((restored / "entry").read_bytes(), data)
            self.assertEqual(extract["bytes"], len(data))
            self.assertGreater(extract["extract_s"], 0)
            with self.assertRaises(FileExistsError):
                unpack_cache(archive, root / "fresh")

    def test_missing_cache_is_not_an_empty_warm_run(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.assertIsNone(pack_cache(root, root / "missing", root / "cache.tgz"))
            self.assertFalse((root / "cache.tgz").exists())
            with self.assertRaises(ValueError):
                pack_cache(root / "home", root, root / "cache.tgz")

    def test_rejects_escape_links_and_unrelated_home_files_before_extracting(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for i, name in enumerate(("../escape", ".ssh/config", ".cache/go-build/link")):
                with self.subTest(name=name):
                    archive = root / "cache.tgz"
                    make_invalid_archive(archive, name)
                    with self.assertRaises(ValueError):
                        unpack_cache(archive, root / str(i))
                    self.assertFalse((root / "escape").exists())

    def test_concurrent_reports_never_mix_or_replace_evidence(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "report.json"
            records = [{"run": i, "payload": str(i) * 16384} for i in range(4)]
            with ThreadPoolExecutor(max_workers=4) as pool:
                writers = [pool.submit(write_json, path, record) for record in records]
            winners = [i for i, writer in enumerate(writers) if writer.exception(timeout=5) is None]
            self.assertEqual(len(winners), 1)
            self.assertEqual(json.loads(path.read_bytes()), records[winners[0]])
            for i, writer in enumerate(writers):
                if i != winners[0]:
                    self.assertIsInstance(writer.exception(timeout=5), FileExistsError)

    def test_only_preexisting_go_actions_count_as_restored(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "go.mod").write_text("module example.org/sample\n", encoding="utf-8")
            (root / "value.go").write_text("package sample\nconst X = 1\n", encoding="utf-8")
            cache = root / ".cache/go-build"
            graph = root / "graph.json"
            env = dict(os.environ, GOTOOLCHAIN="local", GOENV="off", GOWORK="off",
                       GOPROXY="off", GOCACHEPROG="", GOFLAGS="", GOCACHE=str(cache))
            command = ["go", "build", f"-debug-actiongraph={graph}", "."]
            subprocess.run(command, cwd=root, env=env, check=True, timeout=30)
            first = action_counts(graph, set())
            self.assertEqual(first["compile"], 1)
            self.assertEqual(first["restored_hits"], 0)
            archive = root / "cache.tgz"
            pack_cache(root, cache, archive)
            restored, _ = unpack_cache(archive, root / "restored")
            before = cache_actions(restored)
            env["GOCACHE"] = str(restored)
            subprocess.run(command, cwd=root, env=env, check=True, timeout=30)
            second = action_counts(graph, before)
            self.assertEqual(second["compile"], 0)
            self.assertEqual(second["restored_hits"], 1)
            self.assertEqual(action_counts(graph, set())["restored_hits"], 0)


class EvidenceTest(unittest.TestCase):
    def setUp(self) -> None:
        identity = {"revision": "a" * 40, "runner_class": "linux-x64-4", "go_version": "go version go1.27.5 linux/amd64"}
        archive = {"sha256": "b" * 64, "bytes": 100}
        self.producer = dict(identity, role="producer", cache_tgz=dict(archive, pack_s=3),
                             tree_tgz={"sha256": "c" * 64, "bytes": 1000})
        arm = {"exit_code": 0, "tests": 1, "evidence_sha256": "d" * 64,
               "tool_version": identity["go_version"], "compile": 2, "restored_hits": 0}
        self.consumer = dict(identity, role="consumer", suite="stdlib", cold_first=False,
                             tree_tgz=self.producer["tree_tgz"], cache_tgz=archive,
                             extract={"extract_s": 2, "bytes": 500},
                             warm=dict(arm, wall_s=10, restored_hits=1), cold=dict(arm, wall_s=14))
        run = {"exit_code": 0, "runner_minutes": 10, "critical_path_s": 60, "evidence_sha256": "e" * 64,
               "tool_version": identity["go_version"], "runner_class": identity["runner_class"],
               "revision": identity["revision"]}
        self.metrics = {"suite": "stdlib", "cache_sha256": archive["sha256"],
                        "upload_s": 1, "download_s": 2, "fanout": 1, "uncertainty_s": 0.1,
                        "warm": dict(run, id="A", cache_bytes=100, restored_hits=3),
                        "cold": dict(run, id="B", cache_bytes=0, restored_hits=0, runner_minutes=9)}

    def test_missing_malformed_or_mismatched_data_never_selects_a_policy(self) -> None:
        cases = [
            (self.producer, self.consumer, None),
            (dict(self.producer, cache_tgz=None), self.consumer, self.metrics),
            (dict(self.producer, revision="f" * 40), self.consumer, self.metrics),
            (self.producer, dict(self.consumer, runner_class="other"), self.metrics),
            (self.producer, dict(self.consumer, extract={}), self.metrics),
            (self.producer, dict(self.consumer, warm=None), self.metrics),
            (self.producer, dict(self.consumer, cold=dict(self.consumer["cold"], exit_code=1)), self.metrics),
            (self.producer, dict(self.consumer, warm=dict(self.consumer["warm"], wall_s=None)), self.metrics),
            (self.producer, dict(self.consumer, cache_tgz={"sha256": "f" * 64, "bytes": 100}), self.metrics),
        ]
        for key, value in (("download_s", None), ("download_s", -1), ("upload_s", float("nan")),
                           ("uncertainty_s", False), ("fanout", 0), ("suite", "nopath")):
            cases.append((self.producer, self.consumer, dict(self.metrics, **{key: value})))
        for key, value in (("exit_code", 1), ("id", "A"), ("cache_bytes", 1), ("restored_hits", 1),
                           ("runner_minutes", None), ("critical_path_s", 61), ("tool_version", "other"),
                           ("revision", "f" * 40), ("evidence_sha256", "f" * 64)):
            cold = dict(self.metrics["cold"], **{key: value})
            cases.append((self.producer, self.consumer, dict(self.metrics, cold=cold)))
        for i, case in enumerate(cases):
            with self.subTest(case=i):
                self.assertEqual(break_even(*case)["verdict"], "insufficient_evidence")
        self.assertIsNone(break_even(self.producer, self.consumer, None)["net_s"])

    def test_pack_and_upload_are_shared_over_actual_fanout(self) -> None:
        last = break_even(self.producer, self.consumer, self.metrics)
        self.assertEqual(last["net_s"], -4)
        self.assertEqual(last["verdict"], "drop_cache_transfer")
        shared = break_even(self.producer, self.consumer, dict(self.metrics, fanout=2))
        self.assertEqual(shared["net_s"], -2)
        self.assertEqual(shared["verdict"], "drop_cache_transfer")
        noisy = break_even(self.producer, self.consumer, dict(self.metrics, uncertainty_s=4))
        self.assertEqual(noisy["verdict"], "insufficient_evidence")

    def test_keep_requires_measured_savings_and_attributed_hits(self) -> None:
        self.consumer["cold"]["wall_s"] = 25
        self.metrics["cold"]["runner_minutes"] = 11
        result = break_even(self.producer, self.consumer, self.metrics)
        self.assertEqual(result["net_s"], 7)
        self.assertEqual(result["verdict"], "keep_cache_transfer")
        self.metrics["warm"]["restored_hits"] = 0
        self.assertEqual(break_even(self.producer, self.consumer, self.metrics)["verdict"], "insufficient_evidence")

    def test_repeats_require_independent_counterbalanced_matched_pairs(self) -> None:
        first = break_even(self.producer, self.consumer, self.metrics)
        self.assertEqual(summarize([first]), "insufficient_evidence")
        self.consumer["cold_first"] = True
        second = break_even(self.producer, self.consumer, self.metrics)
        self.assertEqual(summarize([first, second]), "insufficient_evidence")
        self.metrics["warm"]["id"] = "C"
        self.metrics["cold"]["id"] = "D"
        second = break_even(self.producer, self.consumer, self.metrics)
        self.assertEqual(summarize([first, second]), "drop_cache_transfer")
        self.assertEqual(summarize([first, dict(second, revision="f" * 40)]), "insufficient_evidence")


if __name__ == "__main__":
    unittest.main()
