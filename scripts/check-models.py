"""Check released checkpoint artifacts without importing ML dependencies."""
import hashlib
import json
import math
from pathlib import Path
import sys

p = Path(sys.argv[1]) if len(sys.argv) > 1 else Path("release/models")
manifest = json.loads((p / "manifest.json").read_text())
assert manifest["version"] == 1
assert {r["file"] for r in manifest["files"]} == {"writer-primary.json", "writer-alternate.json"}
for record in manifest["files"]:
    raw = (p / record["file"]).read_bytes()
    assert len(raw) == record["bytes"]
    assert hashlib.sha256(raw).hexdigest() == record["sha256"]
    data = json.loads(raw)
    assert data["format"] == "quirklet-tensor-json-v1"
    assert data["source"] == record["source_checkpoint"]
    for tensor in data["tensors"].values():
        assert math.prod(tensor["shape"]) == len(tensor["values"])
        assert all(math.isfinite(v) for v in tensor["values"])
    print(record["file"], "verified")
