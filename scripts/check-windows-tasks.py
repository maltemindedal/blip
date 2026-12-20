"""Exercise VS Code's Windows task commands in a disposable workspace."""

import json
import shutil
import subprocess
import tempfile
from pathlib import Path


def windows_command(label):
    (task,) = (entry for entry in tasks if entry["label"] == label)
    if task["type"] != "process" or task["options"]["cwd"] != "${workspaceFolder}":
        raise ValueError(f"{label} must run directly in the workspace")
    windows = task["windows"]
    return [windows["command"], *windows.get("args", [])]


tasks = json.loads(Path(".vscode/tasks.json").read_text(encoding="utf-8"))["tasks"]
with tempfile.TemporaryDirectory(prefix="Blip tasks ") as directory:
    workspace = Path(directory)
    for file in ("go.mod", "go.sum"):
        shutil.copyfile(file, workspace / file)
    for package in ("cmd/server", "internal/server"):
        shutil.copytree(package, workspace / package)

    build = windows_command("Build (Current Platform)")
    subprocess.run(build, cwd=workspace, check=True, timeout=180)
    binary = workspace / "bin/blip.exe"
    if not binary.is_file() or binary.stat().st_size == 0:
        raise RuntimeError("Build (Current Platform) must produce bin/blip.exe")
    run = windows_command("Run Server")
    if run != [r"${workspaceFolder}\bin\blip.exe"]:
        raise RuntimeError("Run Server must launch the built executable directly")
    print("Windows build produced the Run Server target in a path containing spaces")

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
