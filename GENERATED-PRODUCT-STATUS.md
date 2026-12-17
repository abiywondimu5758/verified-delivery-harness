# Generated-product implementation checkpoint

Status: experimental and disabled by default. Not verified ready for Saturday.

## Implemented

- A separate product path for non-Halden clients, using the existing configured model connection.
- Discovery of declared world tools and stakeholder interviews, with evidence persisted on the order.
- An interpreted JSON application language with deterministic arithmetic, conditions, named tool calls, references, scheduled workflow kinds and receipts. Generated code cannot spawn processes, read files, or make arbitrary network calls.
- Examiner cases generated before the builder request. Cases are not included in builder prompts or product repositories. Both requests currently use separate contexts on the configured Gemini model when only one model is configured; this does not provide diversity of models or guarantee independent reasoning.
- A release gate that checks declared tool/argument names and executes examiner cases with expected effects and receipts.
- Local per-product Git repositories, an issue file, commits naming the run and issue, persisted versioned source artifacts, and stage records. These repositories are local, not GitHub repositories.
- Further generated-product changes can produce new versions; failure at the gate preserves the previous version.
- Request replay protection and server-generated upstream idempotency keys.
- Per-run pause/resume through the local operator CLI and default limits of 10 generation calls and 1,000 committed logical effects. These are operation limits, not dollar-cost limits; rolled-back attempts are not a billing ledger.
- Credential-key redaction and removal of known world secret values before generation.
- Opt-in flag ENABLE_GENERATED_PRODUCTS. It remains false/unset on Contabo.

## Verified locally

Full PostgreSQL-backed tests passed twice with the race detector, followed by go vet. Existing Halden tests remain passing.

The synthetic non-Halden fixture builds an app, announces a release to a mocked world, handles schedule.daily, replays the delivery without repeating the effect, ships two changes, and rejects a deliberately broken change without replacing the live version. A separate expense fixture tests the approval boundary and detects an injected threshold bug. Missing evidence fails before effects. Repository commits are exercised by the lifecycle fixture.

All client data and service envelopes in these new fixtures are synthetic. They are not native traffic captured from the unopened final assignment.

## Real Contabo provider check

An explicitly selected test binary ran in a separate disposable container using the existing GEMINI_MODEL/GEMINI_API_KEY environment. It attempted a synthetic clock application without connecting to Sim Hours. Examiner generation failed on three attempts; the diagnostic attempt confirmed provider_unavailable_http_503. No generated application passed the real provider audit.

## Still required

- Successful real Gemini generation/examination and a substantial set of independently specified business oracles; a trivial clock smoke test alone is insufficient for readiness.
- Verify the full native generic webhook envelope, product routing and virtual timestamp semantics. The experimental adapter refuses missing/ambiguous metadata; this path is not yet verified by a captured final-client envelope.
- Broaden the restricted application language where actual requirements demand date arithmetic, loops over records, asynchronous durable state or other behavior it cannot currently express. Such requirements must fail the gate rather than be silently discarded.
- Add measured provider usage and monetary budget accounting. Current stage records explicitly mark tokens/cost unmetered. Per-run operation caps and pause controls now exist for generated products; STOP_MUTATIONS is also global.
- Configure a persistent repository volume on Contabo before enabling the new path. The production Compose manifest has not been changed by this checkpoint.
- Assess and test live version switching under concurrent traffic, generated webhook approvals, token expiry, provider outages, and interrupted builds. Existing Halden coverage does not prove these for generated products.

No Sim Hours attempt or assignment submission was used. This checkpoint is not a production deployment or a readiness claim.

Additional verification: pause/resume, cached receipt replay while paused, and exhausted effect budgets were tested before effects. The local Docker image built successfully with the required Git executable and non-root repository directory. Subsequent source changes must rebuild the image before deployment. The generic webhook path requires an explicit virtual_now field; it never substitutes a wall-clock webhook timestamp. Whether the real Relay supplies that field remains unverified.
