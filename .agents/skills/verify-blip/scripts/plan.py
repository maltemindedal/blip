"""Suggest Blip checks from Git paths without running the checkout's tools."""

import argparse
import os
import subprocess
import sys
from pathlib import PurePosixPath

SCRIPTS = ".agents/skills/verify-blip/scripts"


def git(*args):
    result = subprocess.run([
        "git", "--no-optional-locks", "-c", "core.fsmonitor=false",
        "-c", "core.warnAmbiguousRefs=true", *args
    ], capture_output=True, env=dict(os.environ, GIT_NO_LAZY_FETCH="1"))
    if result.stderr:
        sys.stderr.buffer.write(result.stderr)
    result.check_returncode()
    # rev-parse can warn about a branch/tag collision and still choose one.
    if args[0] == "rev-parse" and result.stderr:
        raise ValueError("use an unambiguous full ref or commit ID")
    return result.stdout


def filter_overrides():
    # An edited .gitattributes can activate a configured command even for
    # --name-only. Disable both kinds of clean filter for this diff only.
    options = []
    keys = git("config", "--name-only", "-z", "--list").split(b"\0")
    for key in set(keys):
        if key.startswith(b"filter.") and key.endswith((b".clean", b".process")):
            if b"=" in key:
                raise ValueError("cannot override a filter containing '=' with git -c")
            driver = os.fsdecode(key.rsplit(b".", 1)[0])
            options.extend(["-c", os.fsdecode(key) + "=", "-c", driver + ".required=false"])
    return options


def changes(base):
    if git("rev-parse", "--show-prefix") != b"\n":
        raise ValueError("run from the repository root")
    if not base:
        raise ValueError("empty base")
    commit = git("rev-parse", "--verify", "--end-of-options", base + "^{commit}").strip()
    head = git("rev-parse", "--verify", "HEAD").strip()
    forks = git("merge-base", "--all", commit, head).splitlines()
    if len(forks) != 1:
        raise ValueError("multiple merge bases")

    # Keep layers separate so an unstaged reversal cannot hide a staged change.
    # Disabling rename detection includes both the old and new package.
    diff = ("diff", "-z", "--name-only", "--no-renames", "--no-ext-diff",
            "--no-textconv", "--ignore-submodules=none")
    paths = set()
    for data in (
        git(*diff, forks[0], head, "--"),
        git(*diff, "--cached", head, "--"),
        git(*filter_overrides(), *diff, "--"),
        git("ls-files", "-z", "--others", "--exclude-standard"),
    ):
        paths.update(os.fsdecode(p) for p in data.split(b"\0") if p)
    print(f"Merge base {forks[0].decode()} to {head.decode()} plus local changes")
    return paths


def selection(name):
    path = PurePosixPath(name)
    package = str(path.parent)
    if name in ("README.md", "CONTRIBUTING.md") or (
        name.startswith("docs/") and name.endswith(".md")
    ):
        return "documentation mirrors", set()
    if name.endswith("_test.go"):
        if package in ("internal/server", "internal/mutation"):
            return "unit tests and their mutants", {"internal/server", "internal/mutation"}
        if package in ("test/integration", "test/repocheck"):
            return "test package and documentation mirrors", {package}
    if package in ("internal/server", "cmd/server") and (
        name.endswith(".go") or name == "internal/server/testpage.html"
    ):
        return "server, executable, guards and real socket lifecycle", {"..."}
    return "shared, tooling or unknown input", {"..."}


def plan(paths):
    if not paths:
        print("No changes detected. No focused selection.")
        return
    packages = {"test/repocheck"}
    for name in sorted(paths):
        reason, affected = selection(name)
        packages.update(affected)
        print(f"  {ascii(name)} - {reason}")
    if "..." in packages:
        print("Full Go suite including integration and repository checks")
        packages = {"..."}
    print("go test -race -shuffle=on -count=1 -v", *("./" + p for p in sorted(packages)))
    if "..." in packages:
        print(f"{SCRIPTS}/verify.sh all")
    if paths.intersection({"Dockerfile", ".dockerignore"}):
        print("docker build -t blip:dev .")
    if any(p.startswith(SCRIPTS + "/") for p in paths):
        print(f"python3 -I {SCRIPTS}/test_plan.py -v")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("base", help="integration ref, e.g. origin/main")
    print("Advisory only. No checks ran. Keep the full AGENTS.md gate and verify.sh all.")
    try:
        plan(changes(parser.parse_args().base))
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        sys.exit(f"Cannot plan ({error}). Check base and history or run the full gate.")
