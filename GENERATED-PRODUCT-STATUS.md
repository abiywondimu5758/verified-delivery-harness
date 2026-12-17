# Generated-product verification — 2026-12-17

The general product pipeline is implemented and has passed the offline and real-provider checks below. This verifies capabilities; it does not verify the unopened Saturday client's business rules or predict a score. No Sim Hours attempt or submission was used.

## Implemented and tested

- Gemini retries transient HTTP 408/429/500/502/503/504 up to three HTTP attempts with exponential backoff, jitter and context cancellation. Authentication errors fail immediately. A permanent provider outage still fails safely; retries cannot guarantee provider availability.
- Client-specific discovery from actual `view`, people, policy pages, advertised tool schemas and descriptions. A bounded question plan covers every verified stakeholder. Evidence and completed interviews survive interrupted builds.
- A dedicated interpreted application per product, with strict schema compilation, deterministic money/date operations, IANA timezone dates, short-circuit conditions and bounded loops. Generated applications cannot execute shell commands, access files or make arbitrary HTTP requests.
- Separate examiner and builder contexts. Examiner cases are generated first, persisted privately and withheld from builder prompts and product repositories. With one configured provider these contexts use the same Gemini model; they are not independent models.
- Static validation and an examiner gate before release. Every workflow needs test coverage and a stable logical identity. Failed candidates preserve the old version. Coarse failure feedback permits bounded repair without disclosing holdout cases.
- When the factory-token schema advertises `practice_reset`, observed read-service responses enter the source evidence. A candidate must also pass an actual practice-service smoke case at the original virtual clock, with reset before and after, separate effect keys and ephemeral app state. Minted IDs come from actual responses. This gate executes inside a future factory build; no real Sim Hours practice copy was invoked during this verification.
- Per-product local Git repositories, issue file, source commits, persisted immutable artifacts and durable app state. These are local repositories, not GitHub App-created repositories.
- Repeated changes and version switching. An original delivery plan, source version, reads, extraction results and successful effects survive interruption/replay. Upstream idempotency keys remain stable across retries and new transport IDs.
- Native Relay `body` webhook decoding, verified acknowledgement/reply semantics, unique stored run/product routing and durable approval queues. A callback waits for its saved plan, uses the original virtual clock/version, and enforces allowed tools and the original approved amount. Wall-clock webhook timestamps never become decision clocks.
- Bounded concurrent Relay dispatch and transient polling recovery. Existing Halden behavior remains covered.
- Per-run pause/resume and independent, durable reservations: 10 generation calls, 100 fact extractions and 1,000 logical mutation attempts by default. HTTP retries occur within a reserved generation call. These are operation limits, not invoice limits. Global `STOP_MUTATIONS` remains available.
- Provider token usage and elapsed time for completed generation/extraction stages. Cost is an explicit configured-rate estimate only when both account rates are supplied; otherwise cost stays unknown. Failed/aborted requests are not a complete provider billing ledger.
- A non-root runtime with persistent product repository storage. Enabling is explicit through `ENABLE_GENERATED_PRODUCTS=true`.

## Verification evidence

- Full PostgreSQL-backed `go test -race -count=2 ./...`, `go vet ./...`, formatting and `git diff --check` pass.
- The generated lifecycle fixture builds and practice-tests a non-Halden scheduled app, resumes an interrupted builder using the saved examiner, sends one effect across duplicate/new transport IDs, ships two changes and rejects an incorrect release. Pause and exhausted budgets fail before effects.
- Approval tests cover early callback arrival, original-version execution after a policy change, duplicate callbacks, rejection/amount safeguards and queue recovery. A concurrent switch test preserves in-flight code and does not repeat a successful upstream effect after a later failure.
- A dedicated failure/retry test changes both the live policy and incoming clock after a downstream failure. It verifies the original code and decision clock, and exactly one execution of the already-successful effect. This test exposed and fixed a clock overwrite in durable app state.
- CI exposed a small default connection-pool deadlock in the concurrent test. That test now uses the explicit runtime pool size. Runtime capacity is 64 connections, covering both bounded transports, nested durable-effect/budget transactions and background workers. The suite is also run with a four-connection default to reproduce the CI environment for other fixtures.
- The built read-only, non-root container passes the PostgreSQL lifecycle, approval, version-switch, HTTP contract and Halden integration tests. Product Git creation runs inside this container.
- Four opt-in audits on Contabo use the actual configured Gemini connection, without a Sim Hours connection: clock application, expense/scheduled application, discovery planning and customer fact extraction. All four passed together. The expense audit includes independently specified below/at/above-threshold, negative/missing evidence and scheduled-loop oracles. Extraction includes negation and an embedded instruction attack.
- An earlier real generation audit rejected invalid step syntax. The strict parser was retained; explicit grammar examples were added to the builder instruction. The subsequent four-audit run passed. The gate must remain mandatory because model output can still be wrong.

## Native contract provenance and limits

The authenticated Factory contract guide and read-only Relay `tools/list` identify webhook items as `type + webhook_id + body`, with `body={type,timestamp,data}`. The guide specifies `acked` and reply `status`. Fixtures derived from those contracts are labelled accordingly; new business fixtures are synthetic. No final-client traffic has been captured. Relay `deadline` is preserved/logged raw because its value format has not been observed; no guessed unit conversion is applied.

The final scenario was not available in the assigned catalog at inspection. Its exact requirements, generated implementation and performance under the real shift remain unverified. A successful deployment or contract check does not remove that limitation. Deployment outcomes are checked separately in GitHub Actions and on Contabo.
