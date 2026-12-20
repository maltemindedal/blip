"""Exercise VS Code's Windows task commands in a disposable workspace."""

import json
import subprocess
import tempfile
from pathlib import Path


def windows_command(label):
    (task,) = (entry for entry in tasks if entry["label"] == label)
    if task["type"] != "process" or task["options"]["cwd"] != "${workspaceFolder}":
        raise ValueError(f"{label} must run directly in the workspace")
    windows = task["windows"]
    return [windows["command"], *windows["args"]]


tasks = json.loads(Path(".vscode/tasks.json").read_text(encoding="utf-8"))["tasks"]
with tempfile.TemporaryDirectory(prefix="Blip tasks ") as directory:
    workspace = Path(directory)
    (workspace / "bin").mkdir()
    (workspace / "bin/blip.exe").write_bytes(b"fixture")
    (workspace / "tmp").mkdir()
    keep = [workspace / "tmp/keep", workspace / "coverage.out"]
    for path in keep:
        path.write_bytes(b"keep")

    clean = windows_command("Clean Build Artifacts")
    for _ in range(2):
        subprocess.run(clean, cwd=workspace, check=True, timeout=30)
        if (workspace / "bin").exists() or any(p.read_bytes() != b"keep" for p in keep):
            raise RuntimeError("Clean Build Artifacts must remove only bin")
    print("Windows cleanup preserved tmp and coverage.out across two runs")
