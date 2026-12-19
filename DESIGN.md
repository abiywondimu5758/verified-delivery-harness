# Design and verification boundaries

This describes the generated-product path of the [historical harness](https://github.com/abiywondimu5758/verified-delivery-harness/tree/b00c4b7d2ee793ba71a0187290c4d1fb67e615bc). The implementation links below open the submitted tree. The [claim register](CLAIMS.md) distinguishes later work. All examiner logic, release checks and tests live **in this harness repository**. There is no separate checks repository. PostgreSQL holds the private examiner fixtures.

## One order through the system

```mermaid
flowchart TD
    R[Relay or signed MCP] --> O[Validate order and persist state]
    O --> D[Read tools, interview people, assemble mold]
    D --> E[Examiner creates requirements and private cases]
    D --> B[Builder writes a declarative program]
    E -->|Public requirements| B
    E -->|Held-out calls and outputs| G[Static validation and simulated calls]
    B --> G
    G -->|Failure feedback within budget| B
    G -->|Pass including applicable practice check| P[Commit issue, mold and program]
    P --> H[Verify private release and main refs]
    H --> V[Commit active product in PostgreSQL]
    V --> A[Announce release to world]
    R --> T[Delivery]
    V --> T
    T --> L[Resolve logical identity and pin version]
    L --> X[Execute or replay effects and save receipt]
```

### 1. Intake and discovery

[Startup](cmd/factory/main.go) wires the pool, model clients, publisher and transports. [Relay](internal/relay/client.go) polls the native inbox. [HTTP](internal/factory/http.go) handles signed requests. In Relay mode HTTPS can expose a signed health probe. A healthy process alone cannot prove successful Relay polling or a passing business workflow. The stored receipts do not identify the ingress transport.

[Lifecycle](internal/factory/lifecycle.go) persists an order before background work. A worker lock serializes attempts. A new run isolates its product from older runs even when the external ID repeats. The separate built-in Halden and contract smoke paths cannot establish generated-product performance. The worker checks the world expiry and operator pause. Consecutive step failures are bounded, and exhausted model capacity can stop work earlier.

[Discovery](internal/factory/generic_discovery.go) validates the persona list and question plan. Change planning can read prior evidence. The key hashes a persona and question pair. Persisting the answer lets a later pass reuse it. The [conversation index](conversations/README.md) reconciles repeated questions and shows a policy contradiction. The generation mold combines the order text, evidence, virtual clock, advertised schemas, delivery kinds and prior program. The builder sees redacted material. [Practice observations](internal/factory/generic_practice.go) record unavailable searches rather than manufacturing a query.

### 2. Who decides what to test

[buildGeneric](internal/factory/generic.go) uses a separate examiner call. It prefers model slot 1 when configured and otherwise slot 0. Planning and building use slot 0. A different call does not guarantee independent judgment. All observed stages used the same model. [Model transport](internal/wire/model.go) handles provider responses and bounded retries. [Run control](internal/factory/run_control.go) manages the run budget. The examiner's configuration is in [requirements](internal/factory/exam_requirements.go), [source validation](internal/factory/source_contract.go), [argument validation](internal/factory/argument_contract.go), [delivery kinds](internal/factory/delivery_kinds.go) and [generation](internal/factory/generation.go).

The historical path bound the examiner to the mold, checked evidence quotations, case inputs, targets, allowed kinds, required arguments and the ordered tools specified by each requirement. The builder received requirements and corrective feedback. Private case bodies stayed on the examiner side. Shared tool sequences constrain the builder, so this is partial separation. A misleading requirement can mislead both sides.

[Program validation](internal/product/program.go) checks the declarative language against allowed tools. The interpreter exposes effects through a caller supplied by the harness. [Check](internal/product/gate.go) runs each fixture in order, comparing the tool, arguments, call count and requested receipt fields. The host can apply a controlled packing-summary comparator. Every workflow needs a case. Where practice is available, the smoke check selects a case for the build clock and calls practice reset around execution. A reset in the timeline is insufficient evidence of a full business replay. See the [rule matrix](checks/README.md).

### 3. Product publication and activation

The [repository writer](internal/product/repository.go) derives a local directory from run and product, writes the issue, mold and program, commits changed content and pins a release ref. [Checkpointing](internal/factory/verified_release.go) allows publication recovery after a verified build. The [publisher](internal/product/publish.go) checks the configured owner before creation, requires a private repository, atomically pushes the exact object to main and a release branch, and reads the refs back. This guards against acknowledging the wrong SHA. Semantic equivalence is a different question. [RELEASES.md](RELEASES.md) demonstrates the distinction.

The release lock serializes changes for a product. In the generated path `putProduct` changes the stored product and the order becomes `deploying`. A later worker step calls `mark_build_complete` and records acknowledgement before transitioning to `live`. The database switch and remote acknowledgement are separate events. A failure between them can leave traffic using a staged version while announcement retries. A new order is not allowed to inherit a different run's generated product.

### 4. What happens to a delivery during a switch

| Boundary | Mechanism | Failure it addresses |
|---|---|---|
| Same request | [deliver](internal/factory/delivery.go) locks run, product and request ID and looks for a receipt | Duplicate transport requests |
| New request, same logical work | [deliverGeneric](internal/factory/generic.go) keys on run, product, kind and program identity, then reuses the saved logical receipt with the incoming request ID | Redelivery across request IDs |
| Work started before the switch | A separate transaction stores the selected program, original input and version before effects | A retry running under a new policy or clock |
| Individual effect | Logical key, tool and step identity form the effect key. Reuse requires matching arguments. Supported mutations receive a stable idempotency key | Lost replies and partial completion |
| Approval event | Saved plan and approval controls restrict allowed tools and cumulative amounts | A callback substituting an unauthorized operation |

A fresh identity loading the product after the database commit sees the new version. A call that already selected the old program can finish on that program. A retry with a frozen plan follows its original version. Replays depend on stable identities. A remote success followed by a local crash still depends on upstream idempotency. These mechanisms cannot fix a missing action.

[LR-77](deliveries/receipts.jsonl#L131) used 1.0.0. [LR-90](deliveries/receipts.jsonl#L145) used 1.1.0. [again-LR-77](deliveries/receipts.jsonl#L305) still recorded 1.0.0. This is consistent with version pinning. The [switch test](internal/factory/generic_switch_test.go) supplies stronger causal evidence by blocking the old operation, switching, serving new work, releasing the old operation and counting effects on replay.

### 5. Deploying the service itself

[CI/CD](.github/workflows/ci-cd.yml) runs checks, publishes a digest and invokes the restricted [receiver](deploy/receive-release.sh). The [rollout](deploy/release.sh) waits for health and attempts to restore the previous image after failure. This process can restart the service. A customer policy release instead changes an interpreted program inside the running service. Database state and product Git storage need persistent volumes. Secrets belong on the host. Run-scoped tokens in storage require restricted access and protected backups.
