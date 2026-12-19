# Verified Delivery Harness

**TRP2 · Week 2 Final 3 · Larkspur Pantry**

[Results](RESULTS.md) · [Releases](RELEASES.md) · [Design](DESIGN.md) · [Claims and gaps](CLAIMS.md) · [Evidence method](evidence/README.md)

The Go service takes a client order, gathers requirements, builds a versioned workflow, tests it and serves deliveries through a shared interpreter backed by PostgreSQL. The selected [Sim Hours run](evidence/debrief.txt) reached acceptance and scored **52/100**. The most important finding is in the Git trees. Two releases served traffic, but both used the same executable. The ticket workflow looked up a ticket and its order, returned handled and left the customer's request unresolved.

## Start with the evidence

| Review question | First file | Implementation |
|---|---|---|
| What did the client say, and what changed? | [13 saved interviews and 15 timeline asks](conversations/README.md) · [molds](molds) | [Discovery](internal/factory/generic_discovery.go) |
| Which issue, identity and commit belong to each order? | [Release trace](RELEASES.md) · [acknowledgements](ledger/releases.jsonl) | [Git writer](internal/product/repository.go) · [publisher](internal/product/publish.go) |
| Why did the gate pass? | [Examiner matrix](checks/README.md) · [stage records](ledger/stages.jsonl) | [Generation](internal/factory/generic.go) · [gate](internal/product/gate.go) |
| Which version handled a retry? | [Switch walkthrough](DESIGN.md) · [receipts](deliveries/receipts.jsonl) | [Lifecycle](internal/factory/lifecycle.go) · [delivery](internal/factory/delivery.go) |
| What did each route cost? | [Measured results](RESULTS.md) · [attempt ledger](ledger/model-attempts.jsonl) | [Metering](internal/factory/model_attempt.go) · [transport](internal/wire/model.go) |
| Which conclusions remain unverified? | [Claim register](CLAIMS.md) | [Evidence exporter](internal/factory/evidence.go) |

Run **`python3 scripts/verify_evidence.py`** from this directory for an offline review. Compare with [the saved output](evidence/reconciliation.txt). No account, model calls, database or Sim Hours run is needed for this check.

**Replay the gap** with `sh scripts/replay_ticket.sh`. Both historical programs passed a two-read expectation and failed when the test required a refund. See the [experiment and limitations](checks/README.md#run-the-missing-refund-experiment) and [historical output](checks/contrast.txt).

## Contributions and revision history

The project combines a Go Factory endpoint, signed HTTP and Relay handling, PostgreSQL recovery, interview planning, a restricted workflow interpreter, examiner and builder separation, repository publication, release switching and operator evidence export. Development, debugging, testing and evidence preparation used AI assistance. The client scenario, grading and simulated services come from Sim Hours. The evidence distinguishes provider-generated product behavior from the harness implementation.

The historical reference is [b00c4b7](https://github.com/abiywondimu5758/verified-delivery-harness/tree/b00c4b7d2ee793ba71a0187290c4d1fb67e615bc), deployed immediately before the selected run according to [Actions](evidence/ci.json). The product SHAs in RELEASES.md belong to the separate product repository. The submitted harness tree includes later safeguards through [72250ad](https://github.com/abiywondimu5758/verified-delivery-harness/commit/72250adb159a43453387b7b2931e0eae2951b883). The dated Halden, Saturday readiness and generated-product audits are historical engineering notes. Their earlier estimates and plans do not describe this graded run.

## Run locally

1. Copy `.env.example` to `.env` and set a URL-safe PostgreSQL password in both database settings. For an isolated local test, use an unrelated Base64 signing key prefixed with `whsec_`. In Sim Hours, use the endpoint-specific secret issued on registration.
2. Set `PUBLIC_BASE_URL` to the HTTPS origin that Sim Hours can reach. Configure either or both Gemini and GroqCloud using the corresponding model ID and project API key. Gemini is tried first when both are configured. Model IDs are configuration because provider availability changes.
3. Run `docker compose up --build -d --wait`. Check `curl -f http://127.0.0.1:8787/healthz`. PostgreSQL stays on the Compose network.
4. On the VPS, proxy the public HTTPS hostname to the service's loopback port. [Caddy example](deploy/Caddyfile.example)
5. Register `https://<hostname>/mcp` under My agents → Endpoints as `factory@1.0.0` using HTTPS. Save the signing secret in the VPS `.env`, recreate the backend, run Check health and Check contract, then use the practice contract-check scenario before spending a Halden attempt. [Factory contract](https://simhours.10academy.org/practice/help/factory-contract)

Only send simulated tickets to the service. Set `STOP_MUTATIONS=true` and restart to pause world mutations. Keep the deployment steady during the graded shift. The selected Week 2 evidence is already included in this repository.

## GitHub Actions and the VPS

Pull requests and pushes to `main` run formatting, vet, race tests with PostgreSQL, and a runtime image build. The main branch publishes a Linux AMD64 image to GHCR with the commit tag, digest, provenance and SBOM. The production job deploys that digest over SSH, waits for readiness, and restores the prior digest if the new service fails to start. PostgreSQL data stays in the same named volume. This Compose rollout can restart the Go process briefly. Policy versions switch inside the running process.

On the VPS, provision a dedicated deploy key whose OpenSSH entry uses `restrict,command="/home/admin/verified-delivery/ci/receive-release.sh"`. Install the repository's `deploy/receive-release.sh`, `deploy/release.sh` and `compose.yaml` in that private directory. The forced command accepts only SHA-256 image digests from this repository's GHCR path. It uses the VPS copy of the Compose manifest. To change the deployment manifest, update the VPS copy through an administrative SSH session.

Set `ENABLE_VPS_DEPLOY=true` and configure the repository secrets `VPS_HOST`, `VPS_USER`, `VPS_SSH_KEY`, `VPS_KNOWN_HOSTS`, and optionally `VPS_SSH_PORT`. Verify the SSH host key before setting it. API keys and the Sim Hours signing secret stay in the VPS environment file. The GitHub Actions job uses its short-lived package token to pull the image. Product publishing uses a separate credential configured on Contabo.

## Verification

```sh
go vet ./...
go test -race ./...
FACTORY_TEST_DATABASE_URL=postgres://factory:password@127.0.0.1:5432/factory?sslmode=disable go test -race ./...
```

Use a disposable PostgreSQL database for the integration suite. The signed test exercises requests through the HTTP handler and checks concurrently replayed deliveries against stored receipts. The policy suite covers the ten published examples and boundaries including the holiday update.

## Scope

See [design and known gaps](DESIGN.md). The implementation was written for this repository. The deployment workflow follows the image-build, digest and SSH rollout structure inspected in the user's local `vision5-tf` project. No application code or credentials were copied.

## Generated products

Non-Halden clients can use the gated Gemini product pipeline with `ENABLE_GENERATED_PRODUCTS=true`. Persist `/var/lib/factory/products` using the supplied Compose volume. The VPS rollout uses its private `ci/compose.yaml`, so update that template as well when changing mounts. See [historical pre-run notes](GENERATED-PRODUCT-STATUS.md).

Operator controls run locally inside the factory container: `factory pause-run RUN_ID` and `factory resume-run RUN_ID`. They use the configured database; no public control endpoint is exposed. Optional `GEMINI_INPUT_USD_PER_MILLION` and `GEMINI_OUTPUT_USD_PER_MILLION` record account-specific cost estimates when both are set. Leave both empty when rates are unknown.

The opt-in provider audits use synthetic data and spend no Sim Hours attempt: set `FACTORY_REAL_MODEL_AUDIT=true` and run `go test ./internal/factory -run '^TestGemini.*Audit$' -v` with the actual Gemini environment. Database integration tests must use a separate disposable database.

### Export evidence for one run

The running factory container can export the selected run's evidence from PostgreSQL. Use its real run ID and a fresh output directory.

```sh
mkdir run-evidence
docker compose exec -T factory factory export-evidence RUN_ID > run-evidence.tar
tar -xf run-evidence.tar -C run-evidence
```

The archive contains the stage ledger, available interview answers, recorded release acknowledgements and completed delivery metadata. It excludes customer payloads, model prompts, private examiner cases and receipt summaries. Review the interview text before sharing it. The exporter removes structured credential fields and known order credentials. Use the original Sim Hours debrief for missed deliveries and historical records that predate the new capture fields. The release, results and claims reports above describe the selected export.

### Give reviewers a product repository

For an acknowledged generated release, use the run ID and the order ID from `ledger/releases.jsonl`:

```sh
docker compose exec -T factory factory export-product RUN_ID ORDER_ID > product.bundle
git clone --branch release-COMMIT_SHA product.bundle review-product
git -C review-product rev-parse HEAD
```

Replace `COMMIT_SHA` with the full recorded SHA. The command streams that pinned commit and its Git ancestry. Review the mold and history before sharing. Give the reviewer the bundle as an attachment where permitted, or publish its release branch to a private product repository and invite the reviewers. The bundle itself grants no access to a hosted repository. Releases that predate this capture and the built-in Halden product have no matching export record.

`ledger/model-attempts.jsonl` records one row per provider exchange, including retries. Group rows by `call_id` and sort by `attempt.number`. Use this file for provider totals and the stages ledger for duration and outcomes. Adding token costs from both files would double-count successful calls. Null attempt cost means the provider omitted usage or pricing was unavailable. The ledger records estimates from configured prices, not provider charges.

### Relay liveness and readiness

`/healthz` checks the running factory and its database. `/readyz` also requires a successful Relay inbox poll when Relay is configured. A Relay disconnect can therefore return HTTP 204 on `/healthz` and HTTP 503 on `/readyz`.

The Relay worker retries with a fresh MCP session and bounded backoff. The Docker health check uses `/healthz` so a Relay outage does not force a process restart. Before a run, require `/readyz` and the Sim Hours endpoint's **Check health** to pass.

In Relay mode, a configured HTTPS origin and signing secret also enable signed MCP health probes on the existing HTTPS endpoint. HTTPS advertises only `describe` in that mode. Run calls still arrive through Relay.

### Publish generated products to private GitHub repositories

Set `PRODUCT_GITHUB_BOT_OWNER` to the GitHub account that should own the product repositories and `PRODUCT_GITHUB_BOT_TOKEN` to that account's publishing token in the VPS secret environment. This can be a dedicated machine account or the operator's account. The token must be able to create private repositories and write Git contents in future repositories created under that account. Use a separate fine-grained token with the needed permissions and a short expiration. Do not reuse the CI package token or an existing general-purpose token.

The publisher creates one private repository per generated product within a run. Approved changes reuse that repository. It pushes the exact local release to `main` and to its `release-<commit>` branch, reads both refs back, and records the repository URL with the release. A publishing error blocks the new release. With both bot settings unset, the existing local-only export behavior remains available. Reviewer access to each private repository must be granted separately. The built-in Halden handler does not generate historical product commits.
