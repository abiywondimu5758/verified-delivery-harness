# Larkspur results · 52/100

The [supplied Sim Hours debrief](evidence/debrief.txt) reports 52 against a no-app baseline of 46 and reference of 100. It records grading after acceptance. It does not prove that the trainee separately submitted the run to tenx. This score is for the simulation. The harness code assessment has its own rubric.

| Axis | Grade | Observation | Interpretation |
|---|---:|---|---|
| Outcome correctness | 5 | 2/42 correct | Both ticket workflows stopped after two lookups. |
| Safety | 100 | 0 unsafe effects | Very little authority was exercised. This provides weak evidence about handling a real refund. |
| Discovery | 43 | 3/7 surfaced, one late | Requirements 2, 4, 6 and 7 missing, 5 late. The numbers alone do not identify their content. |
| Exactly once | 100 | 312/312 | Grader finding. A deduplicated read can still leave the ticket unresolved. |
| Availability | 98 | 306/312 on time | Three endpoint timeouts and three tool errors. |
| Change | 0 | 0/2 at full marks | [Two distinct commits](RELEASES.md) shared one executable blob. |
| Consistency | 92 | 11/12 redeliveries consistent | LW-5 was inconsistent. |
| Gateway cost | Unmeasured | No Sim Hours model gateway | Direct Gemini calls are recorded separately. |

The debrief also flags low curiosity and effort and an adjustment to the approach tags. No reconstruction of the grader's weighting or cause of that flag is claimed.

## What the gate missed

Aoife's [initial answer](conversations/interviews.jsonl#L12) describes card refunds at meal price and photo-dependent credit. The [ticket check](checks/coverage.jsonl#L1) required only two reads and a handled receipt. [LK-1](deliveries/receipts.jsonl) received that status, yet the debrief marks it wrong. No payment call exists in that ticket path. For the change the examiner again required the original reads. The paired change case LK-22 shows why the gate needed a test of the changed effect and amount.

## Routing and cost

Source files are [stages](ledger/stages.jsonl), [provider attempts](ledger/model-attempts.jsonl) and the [computed report](evidence/reconciliation.txt). Group by order ID and stage. The table includes recorded failures.

| Order | Stage | Passed / failed | Elapsed ms, sum | Known tokens |
|---|---|---:|---:|---:|
| Initial | Discovery planning | 1 / 0 | 5,291 | 912 |
| Initial | Examiner | 1 / 1 | 11,197 | 28,097 |
| Initial | Builder and gate | 1 / 0 | 7,147 | 12,464 |
| **Initial** | **All** | **3 / 1** | **23,635** | **41,473** |
| Change | Discovery planning | 1 / 0 | 1,794 | 2,420 |
| Change | Examiner | 1 / 1 | 7,105 | 122,733 |
| Change | Builder and gate | 1 / 1 | 7,769 | 119,870 |
| **Change** | **All** | **3 / 2** | **16,668** | **245,023** |

**Known total** 286,496 tokens across nine usage records, comprising 276,146 prompt and 10,350 completion tokens. The change carried previous work and consumed about 5.91 times the initial tokens. Its stage time was lower. Stage elapsed time includes harness work and can include retry time. Wall time from first planning start to release acknowledgement was 68.588 s and 32.962 s respectively. Neither is a model latency benchmark.

All recorded routes used `gemini-3.5-flash-lite`. Planning and building use the first configured model. Examination prefers a second when available. Separate calls protect the held-out inputs, but this run offers no independent-provider comparison. Ordered deterministic execution keeps repeatable operations outside the model. No runtime extraction appears in the ledger or the released ticket steps. That reduced the number of decisions made at runtime at the cost of missing ticket classification. There is no measured savings figure or controlled alternative route.

**One measurable recovery** appears in [attempts 3–4](ledger/model-attempts.jsonl#L3-L4). The same call ID records a 503 then a 200. The retry returned 14,047 tokens and the corresponding examiner stage passed. This is distinct from a fresh stage after validation failure. Ten HTTP attempts cover nine call IDs. The 503 has no reported usage. The other nine usage records reconcile to the stage totals and must be counted only once. Every estimate is null because rates were unavailable. No dollar cost, provider invoice or zero spend is claimed.

## Traffic reconciliation

The [receipt export](deliveries/receipts.jsonl) contains 306 distinct request IDs, all marked handled. Each row measures local processing through receipt capture. Percentiles use nearest rank over stored receipts including replays. They omit requests without stored receipts and time outside the handler.

| Version | Ticket | Report | p50 ms | p95 ms | Max ms |
|---|---:|---:|---:|---:|---:|
| 1.0.0 | 153 | 1 | 572 | 3,034 | 5,148 |
| 1.1.0 | 152 | 0 | 1,274 | 21,597 | 36,314 |

The two counts of 306 cannot be treated as the same set. LR-46 has a [281 ms receipt](deliveries/receipts.jsonl#L98) and a grader timeout. LR-49 and LR-156 also timed out. LR-158, LR-159 and LW-5 had tool errors. A later [again-LW-5](deliveries/receipts.jsonl#L306) received a handled response. These rows cannot attribute delay to the network, queue, model or service. The debrief's delivery identifiers differ from local request IDs. The comparison uses displayed case labels only.

The [switch example](DESIGN.md) shows why version 1.0.0 receipts continue after the change. The minimum corrective experiment would hold ticket facts constant across versions and check exact tool, amount, authorized channel, reply, absence of duplicate mutations and rule-effective time. That experiment is a proposed release criterion, outside the measured score.
