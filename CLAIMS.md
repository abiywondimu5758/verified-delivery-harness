# Claim register and limitations

**Scope.** The selected result belongs to [one graded simulation](evidence/debrief.txt). The original harness revision is inferred from [deployment history](evidence/ci.json). The evidence commit includes later engineering and this retrospective. Neither later fixes nor laboratory tests earned the recorded score.

| Claim | Evidence a reviewer can inspect | Boundary and disclosed gap |
|---|---|---|
| Discovery captured client evidence and assembled two molds | [Conversations](conversations/README.md), [initial](molds/1.0.0.json), [change](molds/1.1.0.json) | 15 timeline asks, 13 unique saved pairs, 3/7 hidden requirements surfaced including one late. The source of every undisclosed requirement remains unknown. Practice searches were skipped. Extracts omit the complete private molds. |
| The harness created tracked issues and published two exact product commits | [Release register](RELEASES.md), [owner](evidence/repository.json), [original](evidence/git-1.0.0.json), [change](evidence/git-1.1.0.json), [publisher](internal/product/publish.go) | Owner-account token and local Factory Builder identity. No independent bot account, GitHub App or GitHub issue numbers. Issue files are minimal and created at packaging time. A fresh clone verified both refs with owner access. Reviewer access is unconfirmed. |
| The examiner and builder ran separately and gated both releases | [Coverage](checks/coverage.jsonl), [checks and misses](checks/README.md), [stage ledger](ledger/stages.jsonl) | Same recorded model. Public obligations include tool order. The retained examiner coverage is a projection, without private fixtures, rejected drafts or individual execution logs. A successful gate missed missing customer effects. The change left the executable unchanged. |
| Both versions served traffic | [Receipts](deliveries/receipts.jsonl), [change-over](DESIGN.md), [isolated tests](checks/postgres-retest.txt) | Completed local receipts omit failed work. A receipt does not prove an on-time answer, correct effect or successful settlement. The actual ingress route is absent from the receipt schema. |
| Model usage and retry are measurable | [Attempts](ledger/model-attempts.jsonl), [reconciliation](evidence/reconciliation.txt), [results](RESULTS.md) | One unpriced, unmetered 503. No configured rates on any row. No gateway bill, independent invoice, controlled routing comparison or cost savings claim. |
| The run reached acceptance and scored 52 | [Debrief copy](evidence/debrief.txt) and [results](RESULTS.md) | 2/42 correct, 0/2 change checks at full marks, six late or failed responses and one inconsistent redelivery. Safety and exactly-once results do not demonstrate working refund, subscription, approval or cutoff paths. No assertion about tenx submission status or interview marks. |

## Later work and risks

The [controlled comparison](checks/contrast.txt) demonstrates that the historical product is read-only for ticket requests. Its approval path reads state without moving money. The settlement reply is conditional on previously stored state. The measured workflow offered no complete approval-to-payment chain.

Subsequent [change checks](internal/factory/argument_contract.go), [source checks](internal/factory/source_contract.go), [Larkspur candidate](internal/factory/larkspur_direct.go) and [meal calculation](internal/product/meal_adjustment.go) are visible on main. The candidate contains scenario-specific defaults and depends on usable receipt fields. It is subject to the examiner. It does not establish a general solution or verified native payment, credit, subscription or approval completion. No later live improvement is claimed.

[Two later failed orders](evidence/later-attempts.jsonl) show the last recorded errors for separate runs. One rejected an unexpected builder envelope and the other rejected a ticket fixture. Their counters are internal worker attempts. The last error alone cannot reconstruct all failures or identify the unknown envelope fields. Neither order belongs in the selected release totals.

This evidence was assembled after the run. Git object checks establish consistency with the recorded object IDs. They cannot authenticate a pasted debrief or independently attest the database. The [method](evidence/README.md) states what was exported, derived, tested and omitted.
