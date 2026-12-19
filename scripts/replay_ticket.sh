#!/bin/sh
set -eu
root=$(CDPATH='' cd "$(dirname "$0")/.." && pwd)
cd "$root"
tmp=$(mktemp -d)
trap 'rm -f "$tmp/overlay.json"; rmdir "$tmp"' EXIT
python3 - "$tmp/overlay.json" <<'PY'
from pathlib import Path
import sys,json
root = Path.cwd()
Path(sys.argv[1]).write_text(json.dumps({"Replace": {
    str(root/"internal/product/trace_test.go"): str(root/"checks/testdata/trace_test.go")
}}))
PY
TICKET_PROGRAM="$root/checks/testdata/ticket.json" GOPROXY=off go test -overlay="$tmp/overlay.json" -count=1 -v ./internal/product -run '^TestRecordedTicketContrast$'
