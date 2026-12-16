# Halden simulator compatibility audit, 2026-12-16

## Evidence

Read-only calls were made from the deployed VPS to the existing failed run's authenticated world endpoint. No new run was started. No build-complete, reset, payment or helpdesk mutation was invoked.

The live `tools/list` response exposed the Halden policy, helpdesk, payments, approval, discovery and release tools. `policy_list` and `policy_read` succeeded. Unknown ticket and order lookups supplied actual service-error examples.

## Confirmed root cause

The live policy response has an outer MCP structuredContent envelope, then `ok:true`, then `data` containing `tool`, `status`, `replayed`, and `response`. Pages are at `data.response.pages`. The old decoder stopped at `data`, causing discovery to see no pages. The published page is actually named `returns` and titled `Returns policy (version 1)`. Title matching was not the observed cause.

Service errors also use outer `ok:true`, with `data.status:error` and a code in `data.response.error`. Ignoring these could incorrectly acknowledge failed mutations. The shared decoder now unwraps successful service receipts and rejects failed receipts even when callers ignore output.

## Additional confirmed schema mismatches fixed

- Order dates use `delivered_on`.
- `payments_find_orders` requires `query`.
- `teamchat_request_approval` requires `reason`.
- `payments_credit` requires `customer`.
- Original shipping is the order line `SHIP`. Shipping refunds now use a separate refund call with a distinct idempotency key.
- Replacement `out_of_stock` service failures enter the existing refund fallback.

## Verification

Regression tests use the live policy-list receipt shape and a failed financial service receipt. The Halden database integration fixture now wraps operational results in the actual service receipt format. All packages and both database-backed integration tests passed against disposable PostgreSQL 16.

## Remaining limits

Live read-only calls prove the discovery failure and error-envelope mismatch. They do not prove all hidden grader cases. Financial mutations, release announcements, approval decisions, expired-token behavior and a new full live run were not exercised during this audit. Later ask_person transport failures remain unclassified because the old client discards the underlying transport cause. The 30 persona.reply failures are simulator model accounting and cannot establish whether the harness's Gemini calls timed out.

Browser automation was unavailable. Authenticated MCP diagnostics supplied the live schema and response evidence instead.
