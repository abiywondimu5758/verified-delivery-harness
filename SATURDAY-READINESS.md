# Saturday readiness audit — 2026-12-17

Historical audit. See GENERATED-PRODUCT-STATUS.md for the subsequent experimental implementation and its current verification limits.

Status: NOT READY for an unknown client. Contract compatibility is confirmed by the user's Sim Hours result; business readiness is not.

## Evidence and baseline

The supplied Verified Delivery Harness assignment says the final scenario introduces a new client outside the refund desk, with scheduled work, faster traffic, service failures, duplicate events and a change order. The meeting's Relay requirement changes transport, not these application requirements.

Commit a8bcf61 is the last repository commit before the recorded 2026-12-16 22:25:37 +03 Halden run. Timestamp proximity identifies a comparison candidate; it does not prove the exact image used by that run. Diffing that candidate against current HEAD shows transport, tracing and release-record changes while retaining the Halden policy engine.

## Release blockers

- internal/factory/lifecycle.go, advance: rejects new clients whose names do not contain Halden (apart from contract smoke tests).
- The same function only permits the known holiday change and rejects a second policy change.
- internal/factory/delivery.go: rejects delivery kinds other than ticket.created. The final brief explicitly mentions non-message work.
- Discovery questions and the policy engine are specialized to Halden. There is no demonstrated general product generation pipeline, isolated examiner gate, per-product repository creation or stage/cost ledger.
- internal/relay/client.go dispatches messages sequentially. Burst traffic and long deliveries require a deadline/concurrency design and tests before claiming readiness for a faster shift.
- Relay approval handling falls back from a missing product_id to run_id. That mapping must be verified against real webhook envelopes or resolved from stored run/product records; it is not evidence that approvals work over Relay.

## Verification performed

- Fresh race-detector tests passed in all packages.
- Initially the two database integration tests skipped because FACTORY_TEST_DATABASE_URL was unset. They were then run against a separate disposable PostgreSQL 16 instance and passed, including TestHaldenApprovalAndPolicySwitch and TestSignedContractThroughHTTP.
- Existing tests cover worked Halden examples, policy boundaries, refund caps, exchange grounding, discovery resumption, service retries and Relay decoding.
- No Sim Hours attempt, release announcement, payment or assignment submission was made during this audit.

## Required next implementation

Build a general product lifecycle from actual brief/stakeholder/tool-schema evidence: persist a mold and explicit uncertainties, generate a product implementation, evaluate it through an examiner gate, deploy/version it, and route its declared delivery kinds. Exercise it against a synthetic non-Halden client with scheduled work, a novel change, burst traffic, duplicate deliveries and out-of-order approvals. Such fixtures demonstrate capabilities only; they cannot establish the unknown assignment's exact rules or predict a grade.

Capture native envelope fixtures from verified documentation or sanitized actual traffic. Record provenance; distinguish observed fixtures from synthetic test cases. Never describe assumed fixtures as observed.

Readiness requires the above blockers resolved and tested. A passing contract check alone must never be reported as completion of the final assignment.

## Implementation checkpoint after audit

Local changes add bounded Relay dispatch (eight handlers in production, one poll), unique database-backed run/product resolution for approval events, event identity fallback to message_id when webhook_id is absent, and rejection of conflicting/non-object Relay argument fields. Tests exercise overlapping deliveries, a rejected reply, shutdown draining, invalid concurrency, duplicate approval delivery, two separate approvals without webhook IDs, and an unrelated product ID.

The full suite with PostgreSQL enabled passed under the race detector after the concurrency and approval changes. Final verification is repeated after argument-validation changes before committing. No Sim Hours attempts are used.

The user selected an existing build/examiner service. Its connection details are pending. Needed for integration: API documentation and request/response schemas, builder and examiner endpoints, authentication environment-variable names (values via a private secret store), artifact/result retrieval and polling semantics, product repository identity/permissions, and how examiner checks are isolated from builders. A fake local service can test transport and error handling once that real contract is available; it cannot verify the actual remote builder/examiner.

The broader product lifecycle remains unimplemented and unverified pending that integration. This checkpoint is not a readiness claim.

Final checkpoint verification: a repeat run exposed synthetic approval events left by the new test fixture. Cleanup was added, a fresh audit database was created, and `go test -race -count=2 ./...` passed with PostgreSQL enabled, followed by `go vet ./...`. The new tests leave no pending approval events for subsequent runs. Changes are saved locally; no deployment or Sim Hours validation is claimed for this checkpoint.
