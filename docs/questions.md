# Business Logic Questions Log

1. [Password Lockout Policy]
   - **Question**: The prompt defines password rules but not lockout behavior. Should failed logins trigger account lockout?
   - **My Understanding**: Lockout is required to prevent brute-force attempts in an intranet environment.
   - **Solution**: `LOGIN_MAX_ATTEMPTS=5`, `LOGIN_LOCKOUT_MINUTES=15`; 5th failure returns `401`, subsequent attempts return `429` with `locked_until`.

2. [Session Invalidation Mechanism]
   - **Question**: Should session tokens support logout invalidation?
   - **My Understanding**: Yes, since the prompt explicitly requires logout invalidation.
   - **Solution**: JWT with JTI; logout inserts into `revoked_tokens` with TTL equal to remaining token lifetime.

3. [Role vs Data Scope Authorization Order]
   - **Question**: When role is valid but data scope is not, should APIs return `403` or filter results?
   - **My Understanding**: Lists filter silently; detail/write endpoints return `403`.
   - **Solution**: Scope-rewrite for list queries; explicit validation for detail endpoints.

4. [System Admin Scope Behavior]
   - **Question**: Do system admins bypass data scope automatically?
   - **My Understanding**: Scope must still apply; bypass would contradict RBAC + scope model.
   - **Solution**: No implicit bypass; admins require explicit scope grants.

5. [Candidate Deduplication Precedence]
   - **Question**: When phone and ID match different records, which takes precedence?
   - **My Understanding**: ID number is a stronger identifier than phone.
   - **Solution**: Precedence `id_number > phone_number`; merged record retains canonical ID.

6. [Match Score Weight Configuration]
   - **Question**: Is match scoring fixed or configurable?
   - **My Understanding**: Must be configurable per position for meaningful evaluation.
   - **Solution**: Default weights with per-position overrides.

7. [Match Score Determinism]
   - **Question**: How are ties in match score handled?
   - **My Understanding**: Deterministic ordering is required for stable results.
   - **Solution**: `score DESC, updated_at DESC, id ASC`.

8. [Expiration Reminder Window]
   - **Question**: Is the 30-day reminder window configurable?
   - **My Understanding**: Default is 30 days but should allow override per institution.
   - **Solution**: Institution-level override with default fallback.

9. [Auto-Deactivation Timing]
   - **Question**: Does deactivation occur immediately at expiry or via scheduled process?
   - **My Understanding**: Scheduled process is sufficient for intranet systems.
   - **Solution**: Periodic job updates expired records; read-time checks ensure correctness.

10. [Purchase Restriction Scope]
    - **Question**: Is "once per 7 days" applied per SKU, per class, or globally?
    - **My Understanding**: Should apply per controlled medication class to prevent bypass.
    - **Solution**: Restriction keyed by `(client_id, controlled_class_code)`.

11. [Case Number Serial Reset]
    - **Question**: Does the serial reset daily or remain global?
    - **My Understanding**: Resets daily per institution based on format.
    - **Solution**: Per-day, per-institution sequence.

12. [Duplicate Submission Fingerprint]
    - **Question**: Which fields define a duplicate submission within 5 minutes?
    - **My Understanding**: Core identifying fields only, excluding free text.
    - **Solution**: Hash of `(submitter_id, case_type, subject_ref, institution_code)`.

13. [Bulk Resume Import Partial Failure]
    - **Question**: Should import failures roll back the entire batch?
    - **My Understanding**: Partial success is required.
    - **Solution**: Valid rows commit; failures reported per row.

14. [Custom Fields Storage Model]
    - **Question**: How should flexible fields be stored?
    - **My Understanding**: Must support variability across institutions.
    - **Solution**: JSON storage with schema validation per institution.

15. [Similar Candidate Threshold]
    - **Question**: What threshold defines "similar" candidates?
    - **My Understanding**: A minimum similarity threshold is required to avoid weak matches.
    - **Solution**: Jaccard similarity ≥ 0.35 with top-N limit.

16. [Chunked Upload Limits]
    - **Question**: What chunk size, TTL, and file limits apply?
    - **My Understanding**: Defaults are required since not specified.
    - **Solution**: 5MB chunks, 24h TTL, 10GB max file size.

17. [File Validation Rules]
    - **Question**: Should file validation rely on extension only?
    - **My Understanding**: Must validate both extension and actual file content.
    - **Solution**: Extension + magic byte validation; mismatches rejected.

18. [Sensitive Field Encryption Key Management]
    - **Question**: Where and how are encryption keys stored and rotated?
    - **My Understanding**: Local secure storage with versioning is required.
    - **Solution**: On-disk key with restricted permissions and `key_id` for rotation.

19. [Desensitization Enforcement Layer]
    - **Question**: Should masking occur in UI or API?
    - **My Understanding**: Must be enforced at API level for security.
    - **Solution**: Masked responses by default; controlled access for full values.

20. [Audit Log Append-Only Enforcement]
    - **Question**: How is non-modifiability guaranteed?
    - **My Understanding**: Must be enforced at database level.
    - **Solution**: Revoke UPDATE/DELETE; INSERT-only policy.

21. [Audit Diff Granularity]
    - **Question**: Should diffs store full snapshots or field-level changes?
    - **My Understanding**: Field-level diffs are more queryable and efficient.
    - **Solution**: Store per-field differences with before/after values.

22. [Audit Log Export Scope]
    - **Question**: Should export respect data scope?
    - **My Understanding**: Must respect scope unless explicitly elevated.
    - **Solution**: Apply same scope filtering as API reads.

23. [Attachment Access Expiry]
    - **Question**: How long should attachment access links remain valid?
    - **My Understanding**: Short-lived access improves security.
    - **Solution**: 10-minute signed URLs with access logging.

24. [Case Reassignment Visibility]
    - **Question**: Should previous handling records remain visible after reassignment?
    - **My Understanding**: Must remain visible for continuity.
    - **Solution**: Append-only history visible within scope.

25. [Imports Without Institution Mapping]
    - **Question**: What happens if imported data references unknown institutions?
    - **My Understanding**: Must not auto-create institutions.
    - **Solution**: Reject rows with `UNKNOWN_INSTITUTION`.

26. [Fees Module Scope]
    - **Question**: The audit requirement names "fields related to resumes/qualifications/cases/fees," but no fees feature is described elsewhere. Is a fees module in scope?
    - **My Understanding**: Treat fees as a minimal ledger attached to cases (e.g., processing fees) so the audit clause has a real target; defer full billing workflows.
    - **Solution**: Added `case_fees` with `amount`, `currency`, `status`, `case_id`; fee field changes emit audit entries; no standalone fees UI beyond the case detail view.

27. [Client vs Supplier Qualification Modeling]
    - **Question**: Should "client/supplier qualification profiles" be one polymorphic entity or two separate tables?
    - **My Understanding**: One `parties` table with `party_type` ∈ {`client`, `supplier`} avoids duplicated qualification logic and keeps restrictions/purchase FKs uniform.
    - **Solution**: Unified `parties` table with `party_type` discriminator; qualifications, restrictions, and purchase attempts reference `party_id` regardless of type.

28. [Position Lifecycle]
    - **Question**: The `positions` table is named but no lifecycle is defined. What states apply?
    - **My Understanding**: Minimal lifecycle `draft → open → closed → archived`; only `open` positions appear in candidate matching and similar-position results.
    - **Solution**: Added `positions.status` with that enum; matching and similar-position jobs filter on `status='open'`; closed/archived remain readable for audit.

29. [Data Scope Hierarchy Semantics]
    - **Question**: How do institution/department/team grants compose — does an institution grant imply all child departments and teams, and are multiple grants a union or intersection with the role?
    - **My Understanding**: Parent grants imply children (institution ⊇ department ⊇ team); multiple scope grants union together; role is ANDed with the resulting scope set.
    - **Solution**: Middleware expands each grant to its descendant set, unions across grants, then applies `role_permissions ∩ scope_union` to build the final predicate used by list rewrites and detail checks.

30. [Mandatory Case Fields]
    - **Question**: The prompt requires "mandatory key fields" for case submission without enumerating them. Which fields must be present?
    - **My Understanding**: The fields needed to generate the case number and make the ledger searchable: `institution_code`, `case_type`, `subject_ref`, `title`, `occurred_at`, `submitter_id`.
    - **Solution**: Enforced that set as NOT NULL at the DB layer and required at the validator layer; submission fails with `422 MISSING_REQUIRED_FIELD` listing the specific missing fields.
