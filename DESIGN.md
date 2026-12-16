# Interim harness design

## Order and release

The Go service exposes Streamable HTTP MCP on `/mcp`, readiness at `/healthz`, and world callbacks at `/hooks/{product}`. It verifies the raw request body and timestamp before evaluating any MCP method. PostgreSQL stores signed mutation receipts by webhook ID, orders by order ID and deliveries by product and request ID. A retried webhook with a fresh valid signature returns the original tool result. The JSON-RPC envelope carries the current correlation ID.

A background worker reads the documented Halden requirements from the factory token, asks the contact for each rule group, and checks that the practice-world tool list includes the required services. The worker persists the policy version before reporting readiness to Sim Hours. It uses the same release identity when retrying the report. Halden's known holiday change sets an effective virtual timestamp. Delivery plans retain their first policy version, and new tickets are routed using their opening time or the delivery's virtual time. The application token is used for live activity. Outbound world calls accept only the configured Sim Hours HTTPS hostname and reject redirects.

## Tickets and approvals

The model extracts customer-stated facts. Go calculates policy decisions in cents using the simulated clock and order data fetched from the world. The model has no tools, world tokens or authority to approve an effect. If facts are unavailable, the ticket goes to human review. The service stores the decision before making any mutable world call. Ticket-level locks protect concurrent deliveries with different request IDs, while stable, operation-specific keys protect upstream retries. A different request ID for the same ticket receives a receipt tied to the original version.

Signed decisions are queued in PostgreSQL and acknowledged quickly. The approval worker checks the recorded approval ID and amount before effects. It records completion and reuses the original effect keys on retry. This depends on Sim Hours honoring its mutating tool idempotency contract. Project-specific retention and managed encryption for the database are deployment decisions. Run-scoped world tokens are stored in the local database to allow restart recovery, so the database volume and its backups require restricted access.

The brief's holiday credit example applies a 10% promotion after the label fee. The handler caps the principal at the remaining paid amount and then adds the promotion, matching the example's $167.20 offer on a $160 item. Refunds send any eligible shipping through an explicit shipping field if the world schema supports it.

## Known gaps

The interim path uses a fixed Halden ruleset. It does not generate a new app, create product repositories, run private examiner checks or build inside the Sim Hours sandbox. The contract smoke client is treated separately and does not perform Halden money operations. Official live tool schemas are read at runtime and matched to known fields. Provider credentials, production DNS, the deployed port and the official Sim Hours checks must be verified against the actual environment. The local mock and published examples do not establish a live scenario score.
