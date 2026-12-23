"""Archive, Go action graph and matched-run regression cases for issue #443."""

import io
import json
import os
import shutil
import subprocess
import tarfile
import tempfile
import unittest
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from cache_transfer_ci import (
    Record,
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


class SetupTransferTest(unittest.TestCase):
    def test_build_and_every_restore_path_transfer_only_the_tree(self) -> None:
        repo = Path(__file__).resolve().parents[3]
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            stubs = root / "stubs"
            stubs.mkdir()
            uv = root / "uv.tar.gz"
            with tarfile.open(uv, "w:gz") as packed:
                packed.addfile(tarfile.TarInfo("uv-dist/uv"), io.BytesIO())
            for name, body in (
                ("go", 'echo "$HOME/.cache/go-build"'),
                ("curl", f'while [ "$1" != --output ]; do shift; done; cp "{uv}" "$2"'),
                ("sha256sum", "cat >/dev/null"),
            ):
                (stubs / name).write_text(f"#!/bin/sh\n{body}\n", encoding="utf-8")
                (stubs / name).chmod(0o755)

            def setup(job: str, *args: str) -> tuple[Path, Path]:
                workspace, home, temp = (root / job / part for part in ("workspace", "home", "temp"))
                scripts = workspace / ".github/scripts"
                scripts.mkdir(parents=True)
                home.mkdir()
                temp.mkdir()
                for script in ("setup.sh", "env.sh"):
                    shutil.copy(repo / ".github/scripts" / script, scripts / script)
                (scripts / "install-ci-tool.sh").write_text("exit 0\n", encoding="utf-8")
                (workspace / "VERSION").write_text("go1.27.5\n", encoding="utf-8")
                (workspace / ".gitignore").write_text("/bin/\n", encoding="utf-8")
                make = workspace / "src/make.bash"
                make.parent.mkdir()
                make.write_text(
                    "#!/bin/sh\n"
                    'mkdir -p ../bin "$HOME/.cache/go-build"\n'
                    'echo entry >"$HOME/.cache/go-build/entry"\n'
                    "printf '#!/bin/sh\\necho \"logos version go1.27.5\"\\n"
                    "echo \"logos <command> [arguments]\"\\n' >../bin/logos\n"
                    "chmod +x ../bin/logos\n",
                    encoding="utf-8",
                )
                make.chmod(0o755)
                if args[0] == "restore":
                    shutil.copytree(root / "build/home/tc", home / "tc")
                env = {"PATH": f"{stubs}{os.pathsep}{os.environ['PATH']}", "HOME": str(home),
                       "RUNNER_TEMP": str(temp), "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1"}
                subprocess.run(["git", "init", "-q"], cwd=workspace, env=env, check=True, timeout=30)
                subprocess.run(["bash", ".github/scripts/setup.sh", *args], cwd=workspace, env=env,
                               stdout=subprocess.DEVNULL, check=True, timeout=60)
                return workspace, home

            _, producer = setup("build", "build")
            self.assertEqual(os.listdir(producer / "tc"), ["tree.tgz"])
            for job, args in (("restore", ("restore",)), ("nopath", ("restore", "nopath"))):
                with self.subTest(job=job):
                    workspace, home = setup(job, *args)
                    self.assertTrue((workspace / "bin/logos").is_file())
                    self.assertFalse((home / ".cache/go-build").exists())
                    self.assertFalse((home / "tc").exists())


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
        identity: Record = {"revision": "a" * 40, "runner_class": "linux-x64-4", "go_version": "go version go1.27.5 linux/amd64"}
        archive: Record = {"sha256": "b" * 64, "bytes": 100}
        self.tree_tgz: Record = {"sha256": "c" * 64, "bytes": 1000}
        self.producer: Record = dict(identity, role="producer", cache_tgz=dict(archive, pack_s=3),
                                     tree_tgz=self.tree_tgz)
        arm: Record = {"exit_code": 0, "tests": 1, "evidence_sha256": "d" * 64,
                       "tool_version": identity["go_version"], "compile": 2, "restored_hits": 0}
        self.warm_probe: Record = dict(arm, wall_s=10, restored_hits=1)
        self.cold_probe: Record = dict(arm, wall_s=14)
        self.consumer: Record = dict(identity, role="consumer", suite="stdlib", cold_first=False,
                                     tree_tgz=self.tree_tgz, cache_tgz=archive,
                                     extract={"extract_s": 2, "bytes": 500},
                                     warm=self.warm_probe, cold=self.cold_probe)
        run: Record = {"exit_code": 0, "runner_minutes": 10, "critical_path_s": 60, "evidence_sha256": "e" * 64,
                       "tool_version": identity["go_version"], "runner_class": identity["runner_class"],
                       "revision": identity["revision"], "tree_sha256": self.tree_tgz["sha256"]}
        self.runs: dict[str, Record] = {
            "warm": dict(run, id="A", cache_bytes=100, restored_hits=3),
            "cold": dict(run, id="B", cache_bytes=0, restored_hits=0, runner_minutes=9),
        }
        self.metrics: Record = {"suite": "stdlib", "cache_sha256": archive["sha256"],
                                "upload_s": 1, "download_s": 2, "fanout": 1, "uncertainty_s": 0.1,
                                **self.runs}

    def test_four_core_producer_allows_matched_eight_core_runs(self) -> None:
        self.producer["runner_class"] = "depot-ubuntu-24.04-4"
        for row in (self.consumer, self.runs["warm"], self.runs["cold"]):
            row["runner_class"] = "depot-ubuntu-24.04-8"
        result = break_even(self.producer, self.consumer, self.metrics)
        self.assertEqual(result["verdict"], "drop_cache_transfer")
        self.assertEqual(result["net_s"], -4)

    def test_ci_runs_require_explicit_tree_hashes_matching_the_probe(self) -> None:
        with self.subTest(artifact="consumer tree"):
            tree_tgz = dict(self.tree_tgz, sha256="f" * 64)
            consumer: Record = dict(self.consumer, tree_tgz=tree_tgz)
            result = break_even(self.producer, consumer, self.metrics)
            self.assertEqual(result["verdict"], "insufficient_evidence")
        trees: tuple[Record, ...] = ({}, {"tree_sha256": "g" * 64}, {"tree_sha256": "f" * 64})
        for arms in (("warm",), ("cold",), ("warm", "cold")):
            for tree in trees:
                with self.subTest(arms=arms, tree=tree):
                    metrics = self.metrics.copy()
                    for arm in arms:
                        run = self.runs[arm].copy()
                        del run["tree_sha256"]
                        run.update(tree)
                        metrics[arm] = run
                    result = break_even(self.producer, self.consumer, metrics)
                    self.assertEqual(result["verdict"], "insufficient_evidence")

    def test_missing_malformed_or_mismatched_data_never_selects_a_policy(self) -> None:
        cases: list[tuple[Record, Record, Record | None]] = [
            (self.producer, self.consumer, None),
            (dict(self.producer, cache_tgz=None), self.consumer, self.metrics),
            (dict(self.producer, revision="f" * 40), self.consumer, self.metrics),
            (self.producer, dict(self.consumer, runner_class="other"), self.metrics),
            (self.producer, dict(self.consumer, extract={}), self.metrics),
            (self.producer, dict(self.consumer, warm=None), self.metrics),
            (self.producer, dict(self.consumer, cold=dict(self.cold_probe, exit_code=1)), self.metrics),
            (self.producer, dict(self.consumer, warm=dict(self.warm_probe, wall_s=None)), self.metrics),
            (self.producer, dict(self.consumer, cache_tgz={"sha256": "f" * 64, "bytes": 100}), self.metrics),
        ]
        for key, value in (("download_s", None), ("download_s", -1), ("upload_s", float("nan")),
                           ("uncertainty_s", False), ("fanout", 0), ("suite", "nopath")):
            cases.append((self.producer, self.consumer, dict(self.metrics, **{key: value})))
        for key, value in (("exit_code", 1), ("id", "A"), ("cache_bytes", 1), ("restored_hits", 1),
                           ("runner_minutes", None), ("critical_path_s", 61), ("tool_version", "other"),
                           ("revision", "f" * 40), ("evidence_sha256", "f" * 64)):
            cold = dict(self.runs["cold"], **{key: value})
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
        self.cold_probe["wall_s"] = 25
        self.runs["cold"]["runner_minutes"] = 11
        result = break_even(self.producer, self.consumer, self.metrics)
        self.assertEqual(result["net_s"], 7)
        self.assertEqual(result["verdict"], "keep_cache_transfer")
        self.runs["warm"]["restored_hits"] = 0
        self.assertEqual(break_even(self.producer, self.consumer, self.metrics)["verdict"], "insufficient_evidence")

    def test_repeats_require_independent_counterbalanced_matched_pairs(self) -> None:
        first = break_even(self.producer, self.consumer, self.metrics)
        self.assertEqual(summarize([first]), "insufficient_evidence")
        self.consumer["cold_first"] = True
        second = break_even(self.producer, self.consumer, self.metrics)
        self.assertEqual(summarize([first, second]), "insufficient_evidence")
        self.runs["warm"]["id"] = "C"
        self.runs["cold"]["id"] = "D"
        second = break_even(self.producer, self.consumer, self.metrics)
        self.assertEqual(summarize([first, second]), "drop_cache_transfer")
        self.assertEqual(summarize([first, dict(second, revision="f" * 40)]), "insufficient_evidence")
        self.assertEqual(summarize([first, dict(second, producer_runner_class="depot-ubuntu-24.04-2")]), "insufficient_evidence")


if __name__ == "__main__":
    unittest.main()
