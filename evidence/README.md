# Provenance and verification

This folder is a retrospective evidence collection for the selected run. It contains no live endpoint credentials. The protected database and full product repositories remain outside the package.

| File | Method |
|---|---|
| [debrief.txt](debrief.txt) | Trainee-supplied plain text copied from the Sim Hours debrief. Preserves the grade, timeline, issue rows and approach warning. The UI's submission button text is not a submission receipt. |
| [Stages](../ledger/stages.jsonl), [attempts](../ledger/model-attempts.jsonl), [releases](../ledger/releases.jsonl), [receipts](../deliveries/receipts.jsonl), [interviews](../conversations/interviews.jsonl) | Extracted unchanged from the running factory's selected-run export on Contabo. [Exporter](../internal/factory/evidence.go) opens a repeatable-read, read-only transaction. Rows can be ordered by storage update rather than start time. |
| [Examiner coverage](../checks/coverage.jsonl) | Separate read-only projection of retained examiner records joined by the hash of the JSON array of run ID and order ID. Preserves the requirement source, tool sequence and check status expected by the examiner. The mold hash uses the harness key function over the serialized mold. It differs from the raw file digest. |
| [Original](git-1.0.0.json) and [change](git-1.1.0.json) | Fresh private GitHub clone. Saved commit body, release branch tip, main tip, root and issues tree listings, tracked issue text, SHA-256 of the original mold and program bytes, and selected workflow step fields. Step projections omit arguments and expressions. [Repository metadata](repository.json) came from GitHub. |
| [Molds](../molds) | Selected fields from each pinned product mold. Each exported interview object was compared with its keyed mold entry. Full schemas, app code and operational context stay in the product repository. |
| [CI](ci.json) | GitHub Actions run metadata with job conclusions and UTC completion times. |
| [Later attempts](later-attempts.jsonl) | Separate read-only projection of order state and last error for two later runs. Excluded from selected-run sums. |
| [Test logs](../checks/README.md) | Retrospective checks against the historical harness source. Separate from simulation events. |

## Reproduce

```sh
python3 scripts/verify_evidence.py
python3 scripts/verify_evidence.py | diff -u evidence/reconciliation.txt -
```

The script uses the standard library. It checks the run ID across datasets, rebuilds Git commit and tree hashes and issue blobs, joins both gate commits to release entries, checks the exported question set, matches cases to requirements, reconciles known usage by order, provider, model, stage and token total, and calculates receipt statistics. It confirms the unchanged program blob by comparing tree entries. It cannot reconstruct omitted blobs or verify the remote offline. The original [debrief page](https://simhours.10academy.org/practice/runs/01a28f90-61e3-76fa-9e28-5fd1d4d041eb/debrief) requires session access.

For an authorized operator with the original database, export into an empty directory. The command reads a stored run and starts no new simulation.

```sh
docker exec verified-delivery-factory-1 factory export-evidence 01a28f90-61e3-76fa-9e28-5fd1d4d041eb > selected.tar
tar -tf selected.tar
```

An operator should inspect any fresh export before sharing. The deliberately omitted material includes credentials, private examiner inputs, complete customer records, raw provider prompts and responses, and database backups.
