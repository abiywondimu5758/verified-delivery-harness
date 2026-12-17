# Results

Use `ledger/stages.jsonl`, `ledger/releases.jsonl` and `deliveries/receipts.jsonl` from each submitted run. Join build stages to the release by run, order, product and commit. Join runtime extraction using the request ID stored as the ledger order ID. Group stages by stage, provider and model. Group change costs and times by released change order and include work from failed candidates when available. Keep stage elapsed time, delivery processing time and simulator availability separate.

Configured-rate token costs are estimates. Preserve missing usage or price as unknown. Record a routing change only when its reason and a measured comparison are available. These reports have no new Friday-run measurements yet. Existing ledger rows omit some failed or interrupted work, provider retries and unmetered paths, so totals derived today may be incomplete.

Use `ledger/model-attempts.jsonl` as the source of recorded model token and cost totals for runs on the updated harness. Keep rows with unknown usage or pricing in the denominator and report their count. An attempt marked retry planned may have no successor if its context expires during backoff. Stage estimates and attempt estimates overlap. Reconcile them without adding both.
