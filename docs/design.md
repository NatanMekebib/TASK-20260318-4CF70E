# PharmaOps Design Document

> Integrated management platform for pharmaceutical compliance and talent
> operations. Vue 3 SPA backed by a Go/Gin REST API and MySQL 8, deployed to an
> air-gapped intranet with no external service dependencies.

## Architecture Diagram

```mermaid
flowchart LR
    User[Browser SPA] -->|HTTPS REST| FE[Vue 3 SPA + Pinia + Service Worker]
    FE -->|/api/v1| BE[Go 1.22 + Gin API]
    BE --> DB[(MySQL 8)]
    BE --> FS[(Local Storage: uploads/chunks/exports)]
    BE --> KS[(On-disk Key Store: AES-GCM keys + key_id)]

    subgraph Scheduling
      Cron[Internal cron runner]
      Cron --> ExpireQual[qualification:auto-deactivate]
      Cron --> ExpireReminder[qualification:expiry-reminder]
      Cron --> RevokedTokens[auth:purge-revoked-tokens]
      Cron --> ChunkGC[uploads:purge-stale-chunks]
      Cron --> RecoRefresh[match:refresh-similar-index]
    end

    BE --> Scheduling
```

## Case State Machine

```mermaid
stateDiagram-v2
    [*] --> draft
    draft --> submitted: submit (number assigned, dedup-fingerprint check)
    submitted --> assigned: assign(handler_id)
    assigned --> in_progress: start_handling
    in_progress --> pending_info: request_info
    pending_info --> in_progress: info_received
    in_progress --> resolved: resolve
    resolved --> closed: close (ledger sealed)

    assigned --> assigned: reassign (append history, scope-checked)
    in_progress --> assigned: reassign
    submitted --> rejected: reject (reason required)
    in_progress --> rejected: reject
    closed --> reopened: reopen (admin only)
    reopened --> in_progress: resume
```

Transitions are append-only into `case_history`; reassignment never deletes
prior handler records (resolves Q24).

## Qualification State Machine

```mermaid
stateDiagram-v2
    [*] --> active
    active --> expiring_soon: now >= expires_at - reminder_window
    expiring_soon --> expired: now >= expires_at (scheduler)
    active --> expired: read-time check finds now >= expires_at
    expired --> active: renew (new expires_at, audit entry)
    active --> revoked: revoke (admin, reason)
    expiring_soon --> revoked: revoke
    expired --> archived: archive (after retention window)
```

`reminder_window` defaults to 30 days, overridable per institution (Q8).
Deactivation is driven by the scheduler with a read-time guard so a delayed
job never lets an expired record act as active (Q9).

## Purchase Restriction Flow (Controlled / Prescription)

```mermaid
sequenceDiagram
    participant U as Specialist UI
    participant API as Gin API
    participant DB as MySQL

    U->>API: POST /api/v1/purchases (party_id, sku, prescription_file_id)
    API->>DB: SELECT controlled_class_code FROM medications WHERE sku=?
    API->>DB: SELECT MAX(purchased_at) FROM purchases WHERE party_id=? AND controlled_class_code=?
    alt within 7 days
        API-->>U: 409 PURCHASE_RESTRICTED (next_eligible_at)
    else prescription required and missing/invalid
        API-->>U: 422 PRESCRIPTION_REQUIRED
    else allowed
        API->>DB: INSERT purchases + audit entry
        API-->>U: 201 Created
    end
```

The 7-day window is keyed on `(party_id, controlled_class_code)` to prevent
SKU-level bypass within the same controlled class (Q10).

## RBAC + Data Scope Resolution

```mermaid
flowchart TD
    Req[Incoming request] --> Auth[JWT verify + revoked_tokens check]
    Auth --> Roles[Load role_permissions for user]
    Auth --> Scopes[Load scope_grants: institution/department/team]
    Scopes --> Expand[Expand each grant to descendant set]
    Expand --> Union[Union descendant sets]
    Roles --> Intersect{role_permissions intersect scope_union}
    Intersect -->|list endpoint| Rewrite[Append scope predicate to query]
    Intersect -->|detail/write endpoint| Check[Explicit scope assertion -> 403 on miss]
```

Parent grants imply children, multiple grants union, role is ANDed with the
resulting scope set (Q29). System administrators receive no implicit bypass
(Q4). List endpoints filter silently; detail/write endpoints return `403`
(Q3).

## Tech Stack Justification

- **Go 1.22 + Gin**: small binary footprint and zero runtime deps fit an
  intranet rollout; Gin gives lightweight middleware composition for the
  RBAC + scope pipeline, request validation, and audit interceptors required
  on every mutating endpoint.
- **Vue 3 + Pinia + Vite**: component model and store boundaries map cleanly
  to the four operator personas (business / compliance / recruitment /
  sysadmin); single English locale removes i18n surface area; Vite produces
  static assets the Go binary serves directly behind the same origin.
- **MySQL 8**: transactional integrity for state transitions (cases,
  qualifications, purchase windows) and the append-only audit log; CTEs and
  window functions support match-score ordering and scope hierarchy
  expansion without procedural code.
- **Local filesystem storage**: uploads, chunked staging, and CSV/PDF exports
  live under `repo/backend/storage/` so the platform runs without object
  storage. SHA-256 fingerprints provide cross-tenant dedup (Q17).
- **Service worker (read-only shell cache) + IndexedDB queue for resumable
  uploads**: keeps the SPA usable on flaky intranet links and lets large
  attachment uploads survive reloads without a third-party uploader.

## Security + Traceability Notes

- **Auth**: bcrypt (`cost=12`) for password storage; JWT with `JTI`,
  `iat`, 8-hour expiry; logout inserts `JTI` into `revoked_tokens` with TTL
  equal to remaining lifetime (Q2). Revoked tokens GC'd by scheduler.
- **Lockout**: `LOGIN_MAX_ATTEMPTS=5`, `LOGIN_LOCKOUT_MINUTES=15`; 5th
  failure returns `401`, subsequent attempts return `429` with
  `locked_until` (Q1).
- **Sensitive field encryption**: ID numbers and phone numbers encrypted
  with AES-256-GCM; on-disk key file with `0600` permissions, `key_id`
  stamped on every ciphertext column to permit rotation without re-reading
  every row in one batch (Q18).
- **Desensitization at the API boundary**: list responses return masked
  values by default; full values require an explicit role permission and
  emit an audit entry on read (Q19).
- **Audit log**: `audit_events` table is INSERT-only — `UPDATE`/`DELETE`
  privileges revoked from the application DB user (Q20). Diffs stored at
  field granularity (`entity`, `entity_id`, `field`, `before`, `after`,
  `actor_id`, `request_id`, `source_ip`, `at`) (Q21). Audit export reuses
  the same scope predicate as API reads (Q22).
- **Attachment access**: download URLs are 10-minute signed tokens bound to
  `(user_id, file_id, expires_at)`; every redemption is logged (Q23).
- **Case dedup**: 5-minute submission fingerprint is
  `sha256(submitter_id || case_type || subject_ref || institution_code)`
  (Q12). Case numbers are `YYYYMMDD-{institution_code}-{6-digit serial}`
  with a per-day, per-institution serial held in `case_number_sequences`
  under a row lock (Q11).
- **Mandatory case fields**: `institution_code`, `case_type`, `subject_ref`,
  `title`, `occurred_at`, `submitter_id` are NOT NULL at the DB layer and
  validated up front; submission fails with `422 MISSING_REQUIRED_FIELD`
  listing the offending fields (Q30).
- **Candidate dedup**: precedence `id_number > phone_number`; merged record
  retains the canonical ID and links the alias rows for traceability (Q5).
- **Match scoring**: weights default per platform, overridable per position
  (Q6); deterministic ordering is `score DESC, updated_at DESC, id ASC`
  (Q7); explanation rendered from the matched feature bag stored alongside
  the score so reasons stay reproducible.
- **Similar candidates / positions**: Jaccard similarity on the skill set
  with `>= 0.35` threshold and top-N cap (Q15).
- **Bulk resume import**: row-level commit with per-row error report; rows
  referencing unknown institutions are rejected with `UNKNOWN_INSTITUTION`
  rather than auto-creating institutions (Q13, Q25).
- **Custom fields**: stored as JSON columns validated against a per-
  institution schema registry (Q14).
- **Fees**: minimal `case_fees` table (`case_id`, `amount`, `currency`,
  `status`) so the audit clause covering "fees" has a concrete target
  without introducing a standalone billing module (Q26).
- **Parties**: `client` and `supplier` unified under a single `parties`
  table with a `party_type` discriminator so qualifications, restrictions,
  and purchase records share one FK (Q27).
- **Position lifecycle**: `draft → open → closed → archived`; only `open`
  positions enter matching and similar-position results (Q28).

## Offline / No-External-Dependency Notes

- No external auth, payment, notification, map, or AI services are required.
  Match scoring and similar-entity recommendations are computed from MySQL
  aggregates inside the Go process — no model server, no embedding API.
- All static reference data (institution tree seed, controlled medication
  classes, file-magic signatures) ships as bundled JSON under
  `repo/backend/internal/data/`.
- Uploads use chunked, resumable transfer: 5 MB chunks, 24 h staging TTL,
  10 GB max file size (Q16). Chunks are validated for both extension and
  magic bytes; mismatched files are rejected before assembly (Q17).
- Scheduled jobs run from an in-process cron runner so the deployment is a
  single binary plus MySQL — no external scheduler, queue broker, or worker
  pool to install on the intranet host.
- The Vue PWA caches the application shell only; data and attachment reads
  always hit the API so scope and audit rules are never bypassed by stale
  cache entries.
