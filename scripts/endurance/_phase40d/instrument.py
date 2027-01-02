"""Extend the private Phase 40C probe in a clean disposable worktree."""
from pathlib import Path
import subprocess
import sys

here = Path(__file__).resolve().parent
root = Path(sys.argv[1]).resolve()
subprocess.run([sys.executable, here.parent / "_phase40c/instrument.py", root], check=True)


def replace(path, old, new):
    text = path.read_text()
    if text.count(old) != 1:
        raise SystemExit(f"Unexpected source in {path}")
    path.write_text(text.replace(old, new))


(root / "internal/kube/trace_probe.go").write_bytes((here / "transport.go").read_bytes())
replace(root / "internal/kube/sdk.go", "res, err := t.next.RoundTrip(r)",
        "res, err := TraceRead(t.next, r, 1)")
replace(root / "internal/watch/watch.go", "return c.Do(req)", """
 if kube.Replay.Load() {
  client:=*c
  stage:=2
  if kind=="PartialObjectMetadata" {stage=3}
  client.Transport=kube.WatchTrace{Base:c.Transport,Kind:stage}
  return client.Do(req)
 }
 return c.Do(req)""")
