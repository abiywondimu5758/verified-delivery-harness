#!/bin/sh
set -eu
root=$(CDPATH='' cd "$(dirname "$0")/.." && pwd -P)
cd "$root"
python3 - <<'PY'
from pathlib import Path
import os
import shutil
import subprocess
import tempfile

root = Path.cwd()
with tempfile.TemporaryDirectory() as folder:
    work = Path(folder)
    for name in ("go.mod", "go.sum"):
        shutil.copyfile(root / name, work / name)
    shutil.copytree(root / "internal", work / "internal")
    fixtures = root / "checks/testdata"
    shutil.copyfile(fixtures / "trace_test.go", work / "internal/product/trace_test.go")
    env = dict(os.environ, TICKET_PROGRAM=str(fixtures / "ticket.json"),
               GOPROXY="off", GOWORK="off")
    test = "TestRecordedTicketContrast"
    result = subprocess.run(["go", "test", "-count=1", "-v", "./internal/product",
                             "-run", "^" + test + "$"], cwd=work, env=env,
                            stdout=subprocess.PIPE, text=True)
    print(result.stdout, end="")
    if result.returncode or "--- PASS: " + test not in result.stdout:
        raise SystemExit("Ticket comparison did not pass")
PY
