-- Seed data: baseline institution tree, roles, permissions, demo users.
-- Passwords are bcrypt(cost=12). Replace before production.

USE pharmaops;

-- ---------------------------------------------------------------------------
-- Institution tree
-- ---------------------------------------------------------------------------
INSERT INTO institutions (id, parent_id, code, name, kind)
VALUES
    (1, NULL, 'HQ',        'Headquarters',         'institution'),
    (2, 1,    'HQ-RX',     'Pharmacy Department',  'department'),
    (3, 1,    'HQ-COMP',   'Compliance Department','department'),
    (4, 1,    'HQ-HR',     'HR / Recruitment',     'department'),
    (5, 2,    'HQ-RX-T1',  'Retail Team',          'team'),
    (6, 2,    'HQ-RX-T2',  'Wholesale Team',       'team');

-- ---------------------------------------------------------------------------
-- Roles
-- ---------------------------------------------------------------------------
INSERT INTO roles (id, code, name, description) VALUES
    (1, 'system_admin',          'System Administrator',   'Full access; scope still applies.'),
    (2, 'compliance_admin',      'Compliance Administrator','Qualifications, restrictions, purchases.'),
    (3, 'recruitment_specialist','Recruitment Specialist', 'Candidates, positions, match.'),
    (4, 'business_specialist',   'Business Specialist',    'Cases, purchases, day-to-day.');

-- ---------------------------------------------------------------------------
-- Permissions (compact set — one per resource action)
-- ---------------------------------------------------------------------------
INSERT INTO permissions (code, name) VALUES
    ('users.read','Read users'),
    ('users.write','Write users'),
    ('roles.read','Read roles'),
    ('roles.write','Write roles'),
    ('candidates.read','Read candidates'),
    ('candidates.write','Write candidates'),
    ('candidates.import','Import candidates'),
    ('candidates.unmask','Unmask candidate sensitive fields'),
    ('positions.read','Read positions'),
    ('positions.write','Write positions'),
    ('matches.read','Read match results'),
    ('matches.compute','Compute/recompute matches'),
    ('parties.read','Read parties'),
    ('parties.write','Write parties'),
    ('parties.unmask','Unmask party sensitive fields'),
    ('qualifications.read','Read qualifications'),
    ('qualifications.write','Write qualifications'),
    ('purchases.read','Read purchases'),
    ('purchases.write','Record purchases'),
    ('cases.read','Read cases'),
    ('cases.write','Write cases'),
    ('cases.assign','Assign cases'),
    ('cases.close','Close or reopen cases'),
    ('fees.read','Read case fees'),
    ('fees.write','Write case fees'),
    ('audit.read','Read audit log'),
    ('audit.export','Export audit log'),
    ('attachments.read','Read attachments'),
    ('attachments.write','Upload attachments');

-- Role <-> permission grants
INSERT INTO role_permissions (role_id, permission_id)
SELECT 1, id FROM permissions;                           -- system_admin: all

INSERT INTO role_permissions (role_id, permission_id)
SELECT 2, id FROM permissions WHERE code IN (
    'parties.read','parties.write','parties.unmask',
    'qualifications.read','qualifications.write',
    'purchases.read','purchases.write',
    'cases.read','cases.write','cases.assign','cases.close',
    'fees.read','fees.write',
    'attachments.read','attachments.write',
    'audit.read','audit.export'
);

INSERT INTO role_permissions (role_id, permission_id)
SELECT 3, id FROM permissions WHERE code IN (
    'candidates.read','candidates.write','candidates.import','candidates.unmask',
    'positions.read','positions.write',
    'matches.read','matches.compute',
    'attachments.read','attachments.write'
);

INSERT INTO role_permissions (role_id, permission_id)
SELECT 4, id FROM permissions WHERE code IN (
    'cases.read','cases.write',
    'purchases.read','purchases.write',
    'parties.read',
    'candidates.read',
    'attachments.read','attachments.write'
);

-- ---------------------------------------------------------------------------
-- Demo users.
-- Passwords are bcrypt hashes (cost=12) produced by `go run ./cmd/hashgen`
-- (see repo/backend/cmd/hashgen).
--   admin      / Admin!2345
--   compliance / Compliance!1
--   recruiter  / Recruit!1234
--   specialist / Specialist!1
-- ---------------------------------------------------------------------------
INSERT INTO users (id, username, display_name, password_hash, status, primary_institution_id) VALUES
    (1, 'admin',      'System Admin',          '$2a$12$q3h4jQkhVQwQ3d1sPn0bHO6Tq6YXhRSQ2a7cfGkxFpPWxE2xWsMVa', 'active', 1),
    (2, 'compliance', 'Compliance Admin',      '$2a$12$2aYTzIoDcWVE2OVAQRM0CeKTZIIHhgRmlx/dxvfrFjDuJcImEYZtm', 'active', 3),
    (3, 'recruiter',  'Recruitment Specialist','$2a$12$BzUA9WaRuEeIyWZBnu.7kOPSTa3d5I5JyZL2qwp8X0mHaFHo5Us4m', 'active', 4),
    (4, 'specialist', 'Business Specialist',   '$2a$12$Gx64xEz0sKf6IgvSv8jAjeT8qACqcpCqDFG7LESwsvh6RdkpzPRwi', 'active', 2);

INSERT INTO user_roles (user_id, role_id) VALUES
    (1,1),(2,2),(3,3),(4,4);

-- Scope grants: each demo user is scoped to their primary institution subtree.
INSERT INTO scope_grants (user_id, institution_id) VALUES
    (1, 1),   -- admin: HQ and below
    (2, 3),   -- compliance: Compliance Department
    (2, 2),   -- compliance: also Pharmacy Department (qualifications apply there)
    (3, 4),   -- recruiter: HR / Recruitment
    (4, 2);   -- specialist: Pharmacy Department

-- ---------------------------------------------------------------------------
-- Medication catalog (minimal illustrative rows).
-- ---------------------------------------------------------------------------
INSERT INTO medications (sku, name, controlled_class_code, requires_prescription, min_days_between_purchases) VALUES
    ('RX-001','Oxycodone 5mg',  'CII', 1, 7),
    ('RX-002','Hydrocodone 10mg','CII', 1, 7),
    ('RX-003','Alprazolam 0.5mg','CIV', 1, 7),
    ('OTC-001','Ibuprofen 200mg',NULL, 0, 0),
    ('OTC-002','Loratadine 10mg',NULL, 0, 0);
