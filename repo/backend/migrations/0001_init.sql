-- PharmaOps schema. UTF-8, InnoDB, UTC timestamps.
-- Apply once on a fresh database. Audit tables deny UPDATE/DELETE to the
-- application user (see 0003_grants.sql) to enforce append-only policy.

SET time_zone = '+00:00';

CREATE DATABASE IF NOT EXISTS pharmaops DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE pharmaops;

-- ---------------------------------------------------------------------------
-- Institution tree
-- ---------------------------------------------------------------------------
CREATE TABLE institutions (
    id              BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    parent_id       BIGINT UNSIGNED NULL,
    code            VARCHAR(32)  NOT NULL UNIQUE,
    name            VARCHAR(128) NOT NULL,
    kind            ENUM('institution','department','team') NOT NULL,
    reminder_window_days SMALLINT UNSIGNED NULL COMMENT 'override platform default when present',
    custom_field_schema  JSON NULL,
    created_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    CONSTRAINT fk_inst_parent FOREIGN KEY (parent_id) REFERENCES institutions(id),
    INDEX idx_inst_parent (parent_id)
) ENGINE=InnoDB;

-- ---------------------------------------------------------------------------
-- Users, roles, permissions, scope grants
-- ---------------------------------------------------------------------------
CREATE TABLE users (
    id              BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    username        VARCHAR(64)  NOT NULL UNIQUE,
    display_name    VARCHAR(128) NOT NULL,
    password_hash   VARCHAR(128) NOT NULL,
    status          ENUM('active','disabled') NOT NULL DEFAULT 'active',
    primary_institution_id BIGINT UNSIGNED NULL,
    created_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    CONSTRAINT fk_user_inst FOREIGN KEY (primary_institution_id) REFERENCES institutions(id)
) ENGINE=InnoDB;

CREATE TABLE roles (
    id          BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    code        VARCHAR(64)  NOT NULL UNIQUE,
    name        VARCHAR(128) NOT NULL,
    description VARCHAR(255) NULL
) ENGINE=InnoDB;

CREATE TABLE permissions (
    id   BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    code VARCHAR(96) NOT NULL UNIQUE,
    name VARCHAR(128) NOT NULL
) ENGINE=InnoDB;

CREATE TABLE role_permissions (
    role_id       BIGINT UNSIGNED NOT NULL,
    permission_id BIGINT UNSIGNED NOT NULL,
    PRIMARY KEY (role_id, permission_id),
    CONSTRAINT fk_rp_role FOREIGN KEY (role_id) REFERENCES roles(id) ON DELETE CASCADE,
    CONSTRAINT fk_rp_perm FOREIGN KEY (permission_id) REFERENCES permissions(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE user_roles (
    user_id BIGINT UNSIGNED NOT NULL,
    role_id BIGINT UNSIGNED NOT NULL,
    PRIMARY KEY (user_id, role_id),
    CONSTRAINT fk_ur_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT fk_ur_role FOREIGN KEY (role_id) REFERENCES roles(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- Scope grants: (user, institution). Institution may be any node in the tree.
-- Effective scope = union of descendants for each grant.
CREATE TABLE scope_grants (
    id             BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    user_id        BIGINT UNSIGNED NOT NULL,
    institution_id BIGINT UNSIGNED NOT NULL,
    granted_by     BIGINT UNSIGNED NULL,
    created_at     DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    UNIQUE KEY uq_scope (user_id, institution_id),
    CONSTRAINT fk_sg_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT fk_sg_inst FOREIGN KEY (institution_id) REFERENCES institutions(id) ON DELETE CASCADE,
    CONSTRAINT fk_sg_grantor FOREIGN KEY (granted_by) REFERENCES users(id)
) ENGINE=InnoDB;

-- ---------------------------------------------------------------------------
-- Login security: attempts, revoked tokens
-- ---------------------------------------------------------------------------
CREATE TABLE login_attempts (
    id          BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    username    VARCHAR(64) NOT NULL,
    succeeded   TINYINT(1) NOT NULL,
    ip          VARCHAR(64) NULL,
    at          DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    INDEX idx_login_user_time (username, at)
) ENGINE=InnoDB;

CREATE TABLE account_lockouts (
    username     VARCHAR(64) PRIMARY KEY,
    locked_until DATETIME(3) NOT NULL,
    reason       VARCHAR(128) NOT NULL DEFAULT 'threshold'
) ENGINE=InnoDB;

CREATE TABLE revoked_tokens (
    jti        CHAR(36) PRIMARY KEY,
    user_id    BIGINT UNSIGNED NOT NULL,
    revoked_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    expires_at DATETIME(3) NOT NULL,
    INDEX idx_revoked_expires (expires_at),
    CONSTRAINT fk_rt_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- ---------------------------------------------------------------------------
-- Attachments (dedup by SHA-256 fingerprint, chunked staging)
-- ---------------------------------------------------------------------------
CREATE TABLE attachments (
    id              BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    sha256          CHAR(64)  NOT NULL UNIQUE,
    byte_size       BIGINT UNSIGNED NOT NULL,
    content_type    VARCHAR(128) NOT NULL,
    original_name   VARCHAR(255) NOT NULL,
    storage_path    VARCHAR(255) NOT NULL,
    uploaded_by     BIGINT UNSIGNED NULL,
    institution_id  BIGINT UNSIGNED NULL,
    created_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    CONSTRAINT fk_att_user FOREIGN KEY (uploaded_by) REFERENCES users(id),
    CONSTRAINT fk_att_inst FOREIGN KEY (institution_id) REFERENCES institutions(id)
) ENGINE=InnoDB;

CREATE TABLE upload_sessions (
    id              CHAR(36) PRIMARY KEY,
    user_id         BIGINT UNSIGNED NOT NULL,
    institution_id  BIGINT UNSIGNED NULL,
    purpose         VARCHAR(32) NOT NULL,
    original_name   VARCHAR(255) NOT NULL,
    declared_size   BIGINT UNSIGNED NOT NULL,
    declared_sha256 CHAR(64) NULL,
    chunk_size      INT UNSIGNED NOT NULL,
    chunk_count     INT UNSIGNED NOT NULL,
    received_mask   BLOB NOT NULL COMMENT 'bit i = chunk i received',
    status          ENUM('in_progress','completed','expired','canceled') NOT NULL DEFAULT 'in_progress',
    created_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    expires_at      DATETIME(3) NOT NULL,
    completed_at    DATETIME(3) NULL,
    CONSTRAINT fk_upl_user FOREIGN KEY (user_id) REFERENCES users(id)
) ENGINE=InnoDB;

CREATE TABLE attachment_downloads (
    id             BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    attachment_id  BIGINT UNSIGNED NOT NULL,
    user_id        BIGINT UNSIGNED NOT NULL,
    token          CHAR(43) NOT NULL UNIQUE COMMENT 'base64url(32 bytes)',
    expires_at     DATETIME(3) NOT NULL,
    redeemed_at    DATETIME(3) NULL,
    CONSTRAINT fk_ad_att FOREIGN KEY (attachment_id) REFERENCES attachments(id),
    CONSTRAINT fk_ad_user FOREIGN KEY (user_id) REFERENCES users(id)
) ENGINE=InnoDB;

-- ---------------------------------------------------------------------------
-- Parties (clients + suppliers, unified), qualifications, restrictions
-- ---------------------------------------------------------------------------
CREATE TABLE parties (
    id              BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    party_type      ENUM('client','supplier') NOT NULL,
    name            VARCHAR(255) NOT NULL,
    external_code   VARCHAR(64) NULL,
    contact_name    VARCHAR(128) NULL,
    contact_phone_enc   VARBINARY(255) NULL,
    contact_phone_hash  CHAR(64) NULL,
    id_number_enc       VARBINARY(255) NULL,
    id_number_hash      CHAR(64) NULL,
    key_id          VARCHAR(32) NULL,
    institution_id  BIGINT UNSIGNED NOT NULL,
    status          ENUM('active','deactivated') NOT NULL DEFAULT 'active',
    tags            JSON NULL,
    custom_fields   JSON NULL,
    created_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    INDEX idx_party_inst (institution_id),
    INDEX idx_party_phone_hash (contact_phone_hash),
    INDEX idx_party_id_hash (id_number_hash),
    CONSTRAINT fk_party_inst FOREIGN KEY (institution_id) REFERENCES institutions(id)
) ENGINE=InnoDB;

CREATE TABLE qualifications (
    id              BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    party_id        BIGINT UNSIGNED NOT NULL,
    institution_id  BIGINT UNSIGNED NOT NULL,
    qualification_type VARCHAR(64) NOT NULL,
    identifier      VARCHAR(128) NOT NULL,
    issued_at       DATE NULL,
    expires_at      DATE NOT NULL,
    status          ENUM('active','expiring_soon','expired','revoked','archived') NOT NULL DEFAULT 'active',
    attachment_id   BIGINT UNSIGNED NULL,
    notes           VARCHAR(1024) NULL,
    created_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    INDEX idx_qual_party (party_id),
    INDEX idx_qual_inst (institution_id),
    INDEX idx_qual_expires (expires_at),
    INDEX idx_qual_status (status),
    CONSTRAINT fk_qual_party FOREIGN KEY (party_id) REFERENCES parties(id),
    CONSTRAINT fk_qual_inst  FOREIGN KEY (institution_id) REFERENCES institutions(id),
    CONSTRAINT fk_qual_att   FOREIGN KEY (attachment_id) REFERENCES attachments(id)
) ENGINE=InnoDB;

CREATE TABLE medications (
    id                    BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    sku                   VARCHAR(64) NOT NULL UNIQUE,
    name                  VARCHAR(255) NOT NULL,
    controlled_class_code VARCHAR(32) NULL,
    requires_prescription TINYINT(1) NOT NULL DEFAULT 0,
    min_days_between_purchases INT UNSIGNED NOT NULL DEFAULT 0,
    created_at            DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)
) ENGINE=InnoDB;

CREATE TABLE purchases (
    id              BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    party_id        BIGINT UNSIGNED NOT NULL,
    medication_id   BIGINT UNSIGNED NOT NULL,
    sku             VARCHAR(64) NOT NULL,
    controlled_class_code VARCHAR(32) NULL,
    quantity        INT UNSIGNED NOT NULL,
    prescription_attachment_id BIGINT UNSIGNED NULL,
    purchased_at    DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    institution_id  BIGINT UNSIGNED NOT NULL,
    recorded_by     BIGINT UNSIGNED NOT NULL,
    INDEX idx_pur_party_class_time (party_id, controlled_class_code, purchased_at),
    INDEX idx_pur_inst (institution_id),
    CONSTRAINT fk_pur_party FOREIGN KEY (party_id) REFERENCES parties(id),
    CONSTRAINT fk_pur_med   FOREIGN KEY (medication_id) REFERENCES medications(id),
    CONSTRAINT fk_pur_rx    FOREIGN KEY (prescription_attachment_id) REFERENCES attachments(id),
    CONSTRAINT fk_pur_inst  FOREIGN KEY (institution_id) REFERENCES institutions(id),
    CONSTRAINT fk_pur_user  FOREIGN KEY (recorded_by) REFERENCES users(id)
) ENGINE=InnoDB;

-- ---------------------------------------------------------------------------
-- Recruitment: candidates, positions, matches
-- ---------------------------------------------------------------------------
CREATE TABLE candidates (
    id              BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    canonical_id    BIGINT UNSIGNED NULL COMMENT 'points at merge target; NULL if this is canonical',
    name            VARCHAR(128) NOT NULL,
    email           VARCHAR(255) NULL,
    phone_enc       VARBINARY(255) NULL,
    phone_hash      CHAR(64) NULL,
    id_number_enc   VARBINARY(255) NULL,
    id_number_hash  CHAR(64) NULL,
    key_id          VARCHAR(32) NULL,
    education       VARCHAR(128) NULL,
    education_level TINYINT UNSIGNED NULL COMMENT '0=high school .. 5=PhD',
    years_experience INT UNSIGNED NULL,
    current_title   VARCHAR(128) NULL,
    summary         TEXT NULL,
    skills          JSON NOT NULL COMMENT 'array of lowercase skill tokens',
    tags            JSON NULL,
    custom_fields   JSON NULL,
    institution_id  BIGINT UNSIGNED NOT NULL,
    created_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    INDEX idx_cand_inst (institution_id),
    INDEX idx_cand_canonical (canonical_id),
    INDEX idx_cand_phone_hash (phone_hash),
    INDEX idx_cand_id_hash (id_number_hash),
    CONSTRAINT fk_cand_canon FOREIGN KEY (canonical_id) REFERENCES candidates(id),
    CONSTRAINT fk_cand_inst  FOREIGN KEY (institution_id) REFERENCES institutions(id)
) ENGINE=InnoDB;

CREATE TABLE candidate_merges (
    id             BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    survivor_id    BIGINT UNSIGNED NOT NULL,
    absorbed_id    BIGINT UNSIGNED NOT NULL,
    reason         VARCHAR(32) NOT NULL,
    merged_by      BIGINT UNSIGNED NULL,
    merged_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    INDEX idx_cm_survivor (survivor_id),
    INDEX idx_cm_absorbed (absorbed_id),
    CONSTRAINT fk_cm_survivor FOREIGN KEY (survivor_id) REFERENCES candidates(id),
    CONSTRAINT fk_cm_absorbed FOREIGN KEY (absorbed_id) REFERENCES candidates(id)
) ENGINE=InnoDB;

CREATE TABLE positions (
    id              BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    code            VARCHAR(64) NOT NULL UNIQUE,
    title           VARCHAR(128) NOT NULL,
    description     TEXT NULL,
    required_skills JSON NOT NULL,
    nice_to_have    JSON NULL,
    min_education_level TINYINT UNSIGNED NULL,
    min_experience_years INT UNSIGNED NULL,
    weights         JSON NULL COMMENT 'per-position overrides for match weights',
    status          ENUM('draft','open','closed','archived') NOT NULL DEFAULT 'draft',
    institution_id  BIGINT UNSIGNED NOT NULL,
    created_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    INDEX idx_pos_inst (institution_id),
    INDEX idx_pos_status (status),
    CONSTRAINT fk_pos_inst FOREIGN KEY (institution_id) REFERENCES institutions(id)
) ENGINE=InnoDB;

CREATE TABLE position_matches (
    id             BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    position_id    BIGINT UNSIGNED NOT NULL,
    candidate_id   BIGINT UNSIGNED NOT NULL,
    score          SMALLINT UNSIGNED NOT NULL COMMENT '0..100',
    features       JSON NOT NULL COMMENT 'feature bag used to derive the score',
    reasons        JSON NOT NULL,
    computed_at    DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    UNIQUE KEY uq_pm (position_id, candidate_id),
    INDEX idx_pm_score (position_id, score DESC),
    CONSTRAINT fk_pm_pos  FOREIGN KEY (position_id) REFERENCES positions(id) ON DELETE CASCADE,
    CONSTRAINT fk_pm_cand FOREIGN KEY (candidate_id) REFERENCES candidates(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- ---------------------------------------------------------------------------
-- Cases ledger
-- ---------------------------------------------------------------------------
CREATE TABLE case_number_sequences (
    institution_code VARCHAR(32) NOT NULL,
    day              DATE        NOT NULL,
    next_serial      INT UNSIGNED NOT NULL,
    PRIMARY KEY (institution_code, day)
) ENGINE=InnoDB;

CREATE TABLE cases (
    id                BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    case_number       VARCHAR(48) NOT NULL UNIQUE,
    institution_id    BIGINT UNSIGNED NOT NULL,
    institution_code  VARCHAR(32) NOT NULL,
    case_type         VARCHAR(64) NOT NULL,
    subject_ref       VARCHAR(128) NOT NULL,
    title             VARCHAR(255) NOT NULL,
    description       TEXT NULL,
    occurred_at       DATETIME(3) NOT NULL,
    status            ENUM('draft','submitted','assigned','in_progress','pending_info','resolved','closed','rejected','reopened') NOT NULL,
    submitter_id      BIGINT UNSIGNED NOT NULL,
    handler_id        BIGINT UNSIGNED NULL,
    dedup_fingerprint CHAR(64) NULL,
    dedup_window_end  DATETIME(3) NULL COMMENT 'submitter is blocked from re-submitting the same fingerprint until this time',
    custom_fields     JSON NULL,
    tags              JSON NULL,
    created_at        DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at        DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    UNIQUE KEY uq_case_dedup (submitter_id, dedup_fingerprint, dedup_window_end),
    INDEX idx_case_inst (institution_id),
    INDEX idx_case_status (status),
    INDEX idx_case_handler (handler_id),
    CONSTRAINT fk_case_inst      FOREIGN KEY (institution_id) REFERENCES institutions(id),
    CONSTRAINT fk_case_submitter FOREIGN KEY (submitter_id)   REFERENCES users(id),
    CONSTRAINT fk_case_handler   FOREIGN KEY (handler_id)     REFERENCES users(id)
) ENGINE=InnoDB;

CREATE TABLE case_history (
    id          BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    case_id     BIGINT UNSIGNED NOT NULL,
    actor_id    BIGINT UNSIGNED NOT NULL,
    action      VARCHAR(64) NOT NULL,
    from_status VARCHAR(32) NULL,
    to_status   VARCHAR(32) NULL,
    note        TEXT NULL,
    metadata    JSON NULL,
    created_at  DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    INDEX idx_ch_case (case_id, created_at),
    CONSTRAINT fk_ch_case  FOREIGN KEY (case_id) REFERENCES cases(id) ON DELETE CASCADE,
    CONSTRAINT fk_ch_actor FOREIGN KEY (actor_id) REFERENCES users(id)
) ENGINE=InnoDB;

CREATE TABLE case_attachments (
    case_id       BIGINT UNSIGNED NOT NULL,
    attachment_id BIGINT UNSIGNED NOT NULL,
    linked_by     BIGINT UNSIGNED NOT NULL,
    linked_at     DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (case_id, attachment_id),
    CONSTRAINT fk_ca_case FOREIGN KEY (case_id)       REFERENCES cases(id) ON DELETE CASCADE,
    CONSTRAINT fk_ca_att  FOREIGN KEY (attachment_id) REFERENCES attachments(id),
    CONSTRAINT fk_ca_user FOREIGN KEY (linked_by)     REFERENCES users(id)
) ENGINE=InnoDB;

CREATE TABLE case_fees (
    id         BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    case_id    BIGINT UNSIGNED NOT NULL,
    amount     DECIMAL(14,2) NOT NULL,
    currency   CHAR(3) NOT NULL DEFAULT 'USD',
    status     ENUM('pending','paid','waived','refunded') NOT NULL DEFAULT 'pending',
    recorded_by BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    INDEX idx_fee_case (case_id),
    CONSTRAINT fk_fee_case FOREIGN KEY (case_id) REFERENCES cases(id) ON DELETE CASCADE,
    CONSTRAINT fk_fee_user FOREIGN KEY (recorded_by) REFERENCES users(id)
) ENGINE=InnoDB;

-- ---------------------------------------------------------------------------
-- Audit log (append-only via grants)
-- ---------------------------------------------------------------------------
CREATE TABLE audit_events (
    id          BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT,
    at          DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    actor_id    BIGINT UNSIGNED NULL,
    actor_user  VARCHAR(64) NULL,
    action      VARCHAR(64) NOT NULL,
    entity      VARCHAR(64) NOT NULL,
    entity_id   VARCHAR(64) NULL,
    field       VARCHAR(96) NULL,
    before_val  TEXT NULL,
    after_val   TEXT NULL,
    institution_id BIGINT UNSIGNED NULL,
    request_id  CHAR(36) NULL,
    source_ip   VARCHAR(64) NULL,
    metadata    JSON NULL,
    INDEX idx_audit_entity (entity, entity_id),
    INDEX idx_audit_time (at),
    INDEX idx_audit_actor (actor_id),
    INDEX idx_audit_inst (institution_id)
) ENGINE=InnoDB;
