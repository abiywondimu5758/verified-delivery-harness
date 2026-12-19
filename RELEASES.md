# Release register · Larkspur Pantry

**Run** [01a28f90-61e3-76fa-9e28-5fd1d4d041eb](https://simhours.10academy.org/practice/runs/01a28f90-61e3-76fa-9e28-5fd1d4d041eb/debrief) · **Product** `larkspur-order-1` · **Clock** UTC on 19 December 2026. All timestamps below are wall time. The March dates in the molds are simulated time.

| Order and version | World acknowledgement, UTC | Exact product commit | Review inside the harness |
|---|---|---|---|
| larkspur-order-1 · 1.0.0 | 18:30:59.503910235 | [3553597778239cd496c3447f8fe49b96b4077fe6](https://github.com/abiywondimu5758/factory-product-3d6b91f4e62992f7ea437cdce7383f1a/commit/3553597778239cd496c3447f8fe49b96b4077fe6) | [Issue, tree and workflow](evidence/git-1.0.0.json) · [Mold extract](molds/1.0.0.json) |
| larkspur-change-1 · 1.1.0 | 18:49:22.856547697 | [ee9398b9aca418e8796de2757d03487b5a8f4076](https://github.com/abiywondimu5758/factory-product-3d6b91f4e62992f7ea437cdce7383f1a/commit/ee9398b9aca418e8796de2757d03487b5a8f4076) | [Issue, tree and workflow](evidence/git-1.1.0.json) · [Mold extract](molds/1.1.0.json) |

The [release ledger](ledger/releases.jsonl) records acknowledgement after the world call succeeded. The simulation independently records both artifacts in the [debrief](evidence/debrief.txt). [GitHub Actions](evidence/ci.json) places deployment of harness [b00c4b7](https://github.com/abiywondimu5758/verified-delivery-harness/tree/b00c4b7d2ee793ba71a0187290c4d1fb67e615bc) before discovery. This is the historical source reference inferred from deployment chronology. The ledger stores the harness label `factory-json`, without a per-request harness SHA. The later harness changes on main are outside this result.

## Trace the change

1. Read the [change request](molds/1.1.0.json). Missing-item refunds above €20 require accounts approval, spoiled meals with a photo move from credit to card and Thursday packing moves to Tuesday noon.
2. Locate `larkspur-change-1` in [stages](ledger/stages.jsonl) and sort by `started_at`. The successful build used Gemini Flash Lite and recorded the change SHA. [Attempt records](ledger/model-attempts.jsonl) retain the provider evidence. [Checks](checks/coverage.jsonl) show which behavior the examiner required.
3. [SaveRepository](internal/product/repository.go) hashes the order ID to name a Markdown issue. The change issue is `issues/d67119dce49ee0494879266b28a85e2e477aac6253f1fe3e25e509b2b0bf993b.md`. Its text names the run and order. Git author and committer are Factory Builder &lt;factory@localhost&gt;. [GitHubPublisher](internal/product/publish.go) uses the configured account token. GitHub ownership is abiywondimu5758. This is automation under the owner's identity. There is no separately authenticated bot or GitHub Issues API record.
4. A fresh authenticated clone showed both release branches pinned to the stated objects and main at 1.1.0. The change commit's parent is 1.0.0. The two tree listings prove that the issue tree and mold changed while **program.json retained blob 11ed379a298bc889eb69dc92e7f74019af68f514**. Even a perfectly executed switch therefore retained the same workflows.
5. Check [receipt 147](deliveries/receipts.jsonl#L147). LK-22 ran on 1.1.0. The grader lists LK-22 as a wrong outcome. This separates routing success from policy failure.

## Independent review

Run `python3 scripts/verify_evidence.py` from the harness. It rebuilds Git object IDs from the included issue text, tree entries and commit bodies. This verifies internal consistency without needing product access. An authorized reviewer can independently confirm the remote in a clean product clone with the following commands.

```sh
git branch -r --list 'origin/release-*'
git log --all --format='%H %P %an %ae %s'
git diff --name-status 3553597778239cd496c3447f8fe49b96b4077fe6 ee9398b9aca418e8796de2757d03487b5a8f4076
git rev-parse 3553597778239cd496c3447f8fe49b96b4077fe6:program.json ee9398b9aca418e8796de2757d03487b5a8f4076:program.json
```

The product repository is private. The full program and full molds remain there. The two harness-side extracts preserve requests, planned questions, policy and tool observations, tool names and pointers into the interview export. They omit live credentials, the full world view, full schemas, prior app code and private test inputs.
