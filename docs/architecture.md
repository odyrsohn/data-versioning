# Architecture — Data Versioning & GDPR Wipeout Engine

## High-level component & data flow

```mermaid
flowchart LR
    CI[dataset CI job\ndatavault commit] -->|manifests| META[(S3 metadata bucket\ncontent-addressed versions)]
    DSAR[DSAR / legal tooling] -->|"POST /v1/forget\n(bearer token, certified)"| ORCH

    subgraph aws["AWS (Terraform: iac/)"]
        subgraph ecs["ECS Fargate"]
            ORCH[wipeout orchestrator — Go\nSaga state machine]
        end
        HOT[(S3 hot tier)]
        COLD[(S3 cold tier\nIA at 30d)]
        ARCH[(S3 archive tier\nGlacier)]
        CKPT[(durable checkpoints\natomic JSON per saga)]
        SSM[/SSM: /projects/\ndata-versioning/API_TOKEN/]
    end

    ORCH -->|step 1| HOT
    ORCH -->|step 2| COLD
    ORCH -->|step 3| ARCH
    ORCH -->|step 4: metadata purge| META
    ORCH <-->|checkpoint after\nevery step| CKPT
    SSM -.->|API_TOKEN| ORCH
```

## Wipeout saga state machine

```mermaid
stateDiagram-v2
    [*] --> Persisted: POST /v1/forget\n(idempotent per request_id)
    Persisted --> Running: Execute
    Running --> HotPurged: purge hot ✓ → checkpoint
    HotPurged --> ColdPurged: purge cold ✓ → checkpoint
    ColdPurged --> ArchivePurged: purge archive ✓ → checkpoint
    ArchivePurged --> MetadataPurged: purge metadata ✓ → checkpoint
    MetadataPurged --> Completed: checkpoint(status=completed)
    Completed --> [*]

    Running --> Failed: step error\n(e.g. cloud timeout)
    HotPurged --> Failed: step error
    ColdPurged --> Failed: step error
    ArchivePurged --> Failed: step error
    Failed --> Running: Resume()\nboot + 1-min sweep\nskips ✓ steps
```

Every completed step is committed to the durable checkpoint **before** the
next step starts, so a crash or transient timeout resumes exactly where it
stopped — completed purges never re-execute, and no orphaned metadata is
left behind. Steps are idempotent by contract (re-purging an empty prefix is
a no-op), covering the crash-between-step-and-checkpoint window.

## Storage tier lifecycle (FinOps + soft delete)

```mermaid
flowchart LR
    W[object written] --> STD[STANDARD]
    STD -->|cold tier: 30d| IA[STANDARD_IA]
    STD -->|archive tier: on arrival| GL[GLACIER]
    STD -->|hot tier: 90d| EXP[expired]
    DEL[delete / wipeout] --> NC["noncurrent version\n(soft delete via versioning)"]
    NC -->|14–30d lifecycle| WIPE[permanent wipe]
```

## Dataset lineage (datavault)

```mermaid
flowchart LR
    D1["v a1b2 (root)\nsha256 over file hashes"] --> D2["v c3d4\nparent=a1b2"]
    D2 --> D3["v e5f6 golden\nsigned_off_by required"]
    V[datavault verify] -->|checks| D3
    V --> CHK["• version == content hash (tamper)\n• parents resolve, single root\n• acyclic\n• golden ⇒ sign-off"]
```

## Secrets flow

```mermaid
flowchart LR
    TF[Terraform iac/aws/secrets.tf\nignore_changes = value] --> SSM[/SSM: /projects/\ndata-versioning/API_TOKEN/]
    OP[operator\naws ssm put-parameter --overwrite] --> SSM
    SSM -->|ECS secrets valueFrom| ORCH[orchestrator task env]
```
