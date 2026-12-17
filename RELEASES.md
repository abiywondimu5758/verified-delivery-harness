# Releases

The run-specific export places acknowledged releases in `ledger/releases.jsonl`. Each row records the run, order, product, release version, acknowledgement time and the generated product's Git commit when one exists. The acknowledgement time is the harness's wall clock when the world call returned successfully.

Before submission, list the marked runs' releases here with links to the exact commits in the product repositories. Verify each SHA from a clean clone of the repository the reviewer will receive. The built-in Halden path does not produce a product commit. Disclose that gap for historical releases. Populate this report from records and leave missing fields explicit.
