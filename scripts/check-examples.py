"""Exercise the browser and Python decoders on the API reference batch."""

import json
import re
import subprocess
import sys
from pathlib import Path


def example(path, language):
    text = Path(path).read_text(encoding="utf-8")
    return re.findall(r"```" + language + r"\n(.*?)\n```", text, re.S)[0]


guide = "docs/guides/connecting-a-client.md"
batch = example("docs/reference/api.md", "text")
expected = ["one\ntwo", "three"]
for path in ("README.md", guide):
    script = """
class WebSocket {
  addEventListener(name, fn) { this["on" + name] = fn; }
}
const received = [];
console.log = (...args) => received.push(args.at(-1));
""" + example(path, "javascript") + """
ws.onmessage({data: process.argv[1]});
process.stdout.write(JSON.stringify(received));
"""
    result = subprocess.check_output(["node", "-e", script, batch], timeout=10)
    if json.loads(result) != expected:
        sys.exit(f"{path}: unexpected decoded records {result!r}")

# The third-party Python library supplies an async iterator over complete messages.
fixture = """
import sys, types
class Socket:
    async def __aenter__(self): return self
    async def __aexit__(self, *exc): pass
    async def send(self, message): pass
    async def __aiter__(self): yield sys.argv[1]
sys.modules['websockets'] = types.SimpleNamespace(connect=lambda *a, **kw: Socket())
"""
result = subprocess.check_output(
    [sys.executable, "-c", fixture + example(guide, "python"), batch],
    text=True, timeout=10,
)
if result != "".join(f"received: {value}\n" for value in expected):
    sys.exit(f"{guide}: Python decoded {result!r}")
print("Browser and Python examples decoded both records")
subprocess.run(["node", "scripts/check-testpage.cjs"], check=True, timeout=10)
