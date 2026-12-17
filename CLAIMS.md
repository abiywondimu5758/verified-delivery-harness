# Claims

| Claim | Evidence | Boundary |
| --- | --- | --- |
| The harness tests generated applications before staging a release. | `internal/factory/generic.go`, `internal/product/gate.go`, `internal/factory/generic_test.go` | Examiner cases stay out of builder inputs. The examiner can use the same model when only one is configured. Coverage depends on the case set and client evidence. |
| The harness records which version served completed deliveries and exports the identifying metadata per run. | `internal/factory/delivery.go`, `internal/factory/evidence.go`, `internal/factory/evidence_test.go` | The export excludes failed calls without a stored receipt. Use the official run and debrief for misses, timeouts and accepted reply timing. |
| Generated applications have local product commits and order-specific issue files. | `internal/product/repository.go`, `ledger/releases.jsonl` in a run export | The issues are tracked files. Reviewer-accessible product repository hosting needs separate setup and verification. The built-in Halden path does not generate a standalone repository. |
| A new change order receives a new discovery plan informed by prior answers. | `internal/factory/generic_discovery.go`, `internal/factory/generic_test.go` | The rehearsal uses a synthetic client. The real client's rules, delivery schemas and resulting shift scores are still unknown. |

A prospective client should verify the exact release commits, review the exported questions against the real rules, reconcile usage with provider records, and replay a shift with faults and live changes. Local tests cannot establish the results of a Sim Hours run. Neither this file nor the report templates reconstruct historical evidence.

The updated harness can export a cloneable bundle for a recorded generated release. It has no ability to authorize a reviewer on GitHub, and a local bundle does not establish that a hosted repository link works. An earlier run that never produced a product commit cannot be reconstructed as a genuine release.

The attempt ledger records each observed provider HTTP response or transport error without retaining the prompt, key or raw response. Unreported usage, unconfigured pricing, and crashes or storage failures before evidence was written remain gaps.
