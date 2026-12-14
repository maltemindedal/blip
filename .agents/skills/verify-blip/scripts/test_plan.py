"""Exercise the advisory command against disposable Git repositories."""

import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

PLAN = Path(__file__).resolve().with_name("plan.py")
TEST = "go test -race -shuffle=on -count=1 -v "


class PlanTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        self.env.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1")
        self.git("init", "-q")
        self.write("README.md", "base")
        self.write("internal/server/hub.go", "source")
        self.write("test/integration/socket_test.go")
        self.commit()
        self.git("branch", "base")

    def git(self, *args):
        return subprocess.check_output(["git", *args], cwd=self.root, env=self.env)

    def commit(self):
        self.git("add", ".")
        self.git("-c", "user.name=Tester", "-c", "user.email=test@example.org",
                 "commit", "-qm", "fixture")

    def write(self, name, data="change"):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(data)

    def plan(self, base="base", success=True):
        result = subprocess.run([sys.executable, "-I", PLAN, "--", base], cwd=self.root,
                                env=self.env, capture_output=True, text=True)
        self.assertEqual(result.returncode == 0, success, result)
        self.assertIn("Advisory only", result.stdout)
        return result.stdout

    def test_clean_and_bad_base(self):
        self.assertIn("No changes", self.plan())
        for base in ("missing", "--help"):
            self.assertNotIn(TEST, self.plan(base, success=False))

    def test_ambiguous_ref(self):
        self.write("internal/server/hub.go")
        self.commit()
        self.git("tag", "base")
        self.git("config", "core.warnAmbiguousRefs", "false")
        self.assertNotIn(TEST, self.plan(success=False))
        self.assertIn(TEST + "./...", self.plan("refs/heads/base"))

    def test_no_clean_filter(self):
        self.git("config", "filter.example.clean", "touch ran && cat")
        self.git("config", "filter.example.required", "true")
        self.write(".gitattributes", "README.md filter=example")
        self.write("README.md", "edit")
        self.assertIn("README.md", self.plan())
        self.assertFalse((self.root / "ran").exists())
        self.git("config", "filter.a=b.clean", "touch ran && cat")
        self.write(".gitattributes", "README.md filter=a=b")
        self.plan(success=False)
        self.assertFalse((self.root / "ran").exists())

    def test_diverged_branch(self):
        self.git("checkout", "-qb", "topic")
        self.write("docs/guide.md")
        self.commit()
        self.git("checkout", "-q", "base")
        self.write("go.mod")
        self.commit()
        self.git("checkout", "-q", "topic")
        out = self.plan()
        self.assertIn(TEST + "./test/repocheck\n", out)
        self.assertNotIn("go.mod", out)

    def test_all_layers_and_rename(self):
        self.write("docs/branch.md")
        self.commit()
        self.git("mv", "test/integration/socket_test.go", "internal/server/hub_test.go")
        self.write("README.md")
        self.git("add", "README.md")
        self.write("README.md", "base")
        self.write("internal/server/hub_test.go", "unstaged")
        self.write("docs/a\nb.md")
        index = (self.root / ".git/index").read_bytes()
        out = self.plan()
        self.assertEqual(index, (self.root / ".git/index").read_bytes())
        for name in ("README.md", "docs/branch.md", "test/integration/socket_test.go",
                     "internal/server/hub_test.go", r"docs/a\nb.md"):
            self.assertIn(name, out)
        self.assertIn(TEST + "./internal/mutation ./internal/server "
                      "./test/integration ./test/repocheck\n", out)

    def test_deleted_server_and_unstaged_docs(self):
        self.write("README.md")
        (self.root / "internal/server/hub.go").unlink()
        out = self.plan()
        self.assertIn("README.md", out)
        self.assertIn("real socket lifecycle", out)
        self.assertIn(TEST + "./...", out)
        self.assertIn("/verify.sh all", out)

    def test_full_fallback(self):
        for name in ("go.sum", "unknown", "test/integration/new/x_test.go",
                     "internal/server/testpage.html", "Dockerfile", ".dockerignore"):
            with self.subTest(name=name):
                self.write(name)
                out = self.plan()
                self.assertIn(TEST + "./...", out)
                if name in ("Dockerfile", ".dockerignore"):
                    self.assertIn("docker build", out)
                (self.root / name).unlink()


if __name__ == "__main__":
    unittest.main()
