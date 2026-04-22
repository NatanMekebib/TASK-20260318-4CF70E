-- Enforce append-only policy on audit tables at the DB layer (Q20).
-- Run AFTER creating the pharmaops application user. Replace 'pharmaops' with
-- the deployed app username if different.

REVOKE UPDATE, DELETE ON pharmaops.audit_events FROM 'pharmaops'@'%';
-- Keep INSERT + SELECT only.
GRANT INSERT, SELECT ON pharmaops.audit_events TO 'pharmaops'@'%';

-- case_history is append-only in practice; same policy.
REVOKE UPDATE, DELETE ON pharmaops.case_history FROM 'pharmaops'@'%';
GRANT INSERT, SELECT ON pharmaops.case_history TO 'pharmaops'@'%';

FLUSH PRIVILEGES;
