"""Apply numeric-only counters to an isolated, disposable checkout."""
import subprocess
import sys
from pathlib import Path

here = Path(__file__).resolve().parent
dest = Path(sys.argv[1]).resolve()
if dest == here.parents[2] or not (dest / ".git").is_file():
    raise SystemExit("Use a separate disposable worktree")


if subprocess.check_output(["git", "status", "--porcelain"], cwd=dest):
    raise SystemExit("Use a clean disposable worktree")


def patch(path, anchor, addition):
    text = path.read_text()
    if text.count(anchor) != 1:
        raise SystemExit(f"Unexpected source in {path}")
    path.write_text(text.replace(anchor, anchor + addition))


probe = dest / "cmd/clusterdesk/probe.go"
probe.write_bytes((here.parent / "_phase40b/probe.go").read_bytes())
patch(probe, "import (", '\n "clusterdesk.local/clusterdesk/internal/kube"')
patch(probe, "case <-sig:", "\n kube.Replay.Store(true)")
(dest / "internal/kube/reads_probe.go").write_bytes((here / "reads.go").read_bytes())
reader = dest / "internal/kube/list_page.go"
patch(reader, "ns string, query PageQuery) (ResourcePage[T], error) {",
      "\n var decoded int\n defer MeasureRead(ctx, res.Kind, ns, &decoded)()")
patch(reader, "page, err := DecodeResourcePage[T](data, res, query)", "\n decoded=len(data)")
patch(dest / "internal/app/inventory_routes.go",
      "key.section = r.URL.RequestURI()",
      '\n if module=="workloads" { defer kube.MeasureRead(r.Context(),module,key.namespace,nil)() }')
