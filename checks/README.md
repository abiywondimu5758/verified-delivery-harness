# Check inventory and evidence

[Coverage](coverage.jsonl) projects the retained examiner records by run and order. It includes source quotations, mold hash, case names, requirement IDs, ordered tools and expected status. It excludes private input data and simulated service responses. [Stages](../ledger/stages.jsonl) establish gate outcomes at stage granularity. No individual execution timestamps or per-case pass logs are reconstructed.

| Historical requirement in both orders | Expected behavior | What would pass incorrectly |
|---|---|---|
| req_ticket_created | Read ticket, read order, return handled | Any unanswered complaint, omitted refund or missing subscription change after the reads |
| req_packing_report | File a packing report, return handled | A syntactically valid weekly report that lacks operational detail |
| req_approval_decided | Read saved state, return handled | Reading a request without executing an approved action |
| req_refund_settled | Read saved state and reply, return handled | A reply path with no earlier refund or state creation in the ticket workflow |

The historical gate could reject a wrong tool, wrong target argument or missing required call and still accept an inadequate requirement. The same programs passed both times. Run-specific coverage is narrower than the reusable harness's test suite.

## Retrospective tests of b00c4b7

[Local test summary](historical-tests.txt) retains package results and explicit skips from a clean archive of the historical revision, run with `go test -race -count=1 -v ./...`. The optional PostgreSQL and external-provider suites require additional configuration.

[First isolated pass](postgres-first.txt) used the PostgreSQL container to execute the test binary. Repository initialization failed in that environment. [Retest](postgres-retest.txt) used the same Linux test binary with Git available, in the runtime image sharing the isolated database's network namespace. All seven selected tests passed. Services and model calls in these tests are simulated. The injected 503 in the test log is separate from the provider attempt in the run ledger.

| Test in internal/factory | Rule tested | Limit |
|---|---|---|
| [GeneratedSwitchPreservesInFlightVersionAndLogicalReplay](../internal/factory/generic_switch_test.go) | Old work and its replay retain the old version while new work switches | Synthetic traffic |
| [GeneratedRetryRetainsOriginalClockAndSuccessfulEffect](../internal/factory/generic_recovery_test.go) | Retry preserves the decision clock and avoids repeating saved work | Depends on stable keys |
| GeneratedNativeApprovalWaitsForPlanAndPinsVersion | Approval requires a plan and the originating version | No proof of a live Larkspur payment |
| [GenericLifecycleScheduledWorkAndRepeatedChanges](../internal/factory/generic_test.go) | Generation, scheduled work and later changes | A different client fixture |
| GenericExamAndBuilderRecovery | Recovers after invalid generation | Finite repair budget |
| GenericWorkerRecoveryAndPublicationRetry | Recovers a verified candidate for publication | Cannot guarantee GitHub availability |
| [ModelAttemptsPersistAcrossCallerRollback](../internal/factory/model_attempt_test.go) | Records attempts despite caller rollback | Service failure before capture is still possible |

Reproduce in a clean checkout with Git, Go and a disposable PostgreSQL database. Never point the tests at production.

```sh
git worktree add --detach ../historical-harness b00c4b7d2ee793ba71a0187290c4d1fb67e615bc
cd ../historical-harness
go test -race -count=1 ./...
export FACTORY_TEST_DATABASE_URL='postgres://factory:local-integration@127.0.0.1:5432/factory?sslmode=disable'
go test -count=1 -v ./internal/factory -run '^Test(GeneratedSwitchPreservesInFlightVersionAndLogicalReplay|GeneratedRetryRetainsOriginalClockAndSuccessfulEffect|GeneratedNativeApprovalWaitsForPlanAndPinsVersion|GenericLifecycleScheduledWorkAndRepeatedChanges|GenericExamAndBuilderRecovery|GenericWorkerRecoveryAndPublicationRetry|ModelAttemptsPersistAcrossCallerRollback)$'
```

## Release criteria for a follow-up

Require a distinct behavioral assertion for each approved policy change. For one identical set of missing-item facts, compare €20 with €20.01, insist on the verified meal price and check the intended approver. Test photo present and absent, office authority, the cutoff boundary on both sides, duplicate delivery and conflicting approval amounts. For the changed rules verify the actual effects, saved state and customer reply. Block publication when current identifiers or receipt semantics are unknown. These are proposed criteria. The historical gate did not enforce them.

## Run the missing-refund experiment

Run `sh scripts/replay_ticket.sh` from the submission root with Go 1.25 and cached dependencies. The [test](testdata/trace_test.go) uses the single-case comparator inside the real gate. The [ticket fixture](testdata/ticket.json) is a diagnostic excerpt of the ticket workflow and identity extracted identically from both commits. It allows review without product access. The script executes a temporary copy of the code and checks that the named test actually ran.

The [historical output](contrast.txt) was obtained by adding that test to a temporary archive of b00c4b7 and running it against each complete pinned program. The replay uses selected fields from LK-1 and LKO-1. The reads are reduced fixtures. The first expectation reproduces the examiner's tool sequence and status. The second adds a proposed refund check for the €12.50 missing meal in the €59 order, following Aoife's answer. Both products met the first expectation and failed the second with `missing effect 3: payments_refund`. The test passes when it detects that failure. It stops at the missing call, so no native payment result is assumed.

This isolates a single inadequate test. It is neither the private examiner input nor a simulation regrade. A production check would also specify the authorized reason, any required preceding checks, durable state and the customer-facing outcome.
