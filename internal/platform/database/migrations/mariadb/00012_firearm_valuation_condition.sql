-- +goose Up
CREATE TABLE firearm_profile_versions (
    organization_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    firearm_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    version BIGINT UNSIGNED NOT NULL,
    condition_grade VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin,
    condition_notes VARCHAR(2000),
    notes VARCHAR(4000),
    created_by_user_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    created_at VARCHAR(35) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    PRIMARY KEY (organization_id, firearm_id, version),
    CONSTRAINT firearm_profile_versions_firearm_fk FOREIGN KEY (organization_id, firearm_id)
        REFERENCES firearm_records (organization_id, id) ON DELETE RESTRICT,
    CONSTRAINT firearm_profile_versions_version_check CHECK (version > 0),
    CONSTRAINT firearm_profile_versions_grade_check CHECK (
        condition_grade IS NULL OR condition_grade IN ('new', 'excellent', 'very_good', 'good', 'fair', 'poor')
    )
) ENGINE=InnoDB DEFAULT CHARACTER SET=utf8mb4 COLLATE=utf8mb4_bin;

-- A row with a NULL amount withdraws the entry it corrects.
CREATE TABLE firearm_valuations (
    organization_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    firearm_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    amount_cents BIGINT,
    basis VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    valued_on CHAR(10) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    source VARCHAR(200),
    document_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin,
    corrects_valuation_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin,
    created_by_user_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    created_at VARCHAR(35) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    PRIMARY KEY (organization_id, id),
    UNIQUE KEY firearm_valuations_id_firearm (organization_id, id, firearm_id),
    UNIQUE KEY firearm_valuations_correction_unique (organization_id, corrects_valuation_id),
    KEY firearm_valuations_correction_firearm (organization_id, corrects_valuation_id, firearm_id),
    KEY firearm_valuations_firearm_date (organization_id, firearm_id, valued_on DESC, created_at DESC),
    KEY firearm_valuations_document (organization_id, document_id),
    CONSTRAINT firearm_valuations_firearm_fk FOREIGN KEY (organization_id, firearm_id)
        REFERENCES firearm_records (organization_id, id) ON DELETE RESTRICT,
    CONSTRAINT firearm_valuations_document_fk FOREIGN KEY (organization_id, document_id)
        REFERENCES documents (organization_id, id) ON DELETE RESTRICT,
    CONSTRAINT firearm_valuations_correction_fk FOREIGN KEY (organization_id, corrects_valuation_id, firearm_id)
        REFERENCES firearm_valuations (organization_id, id, firearm_id) ON DELETE RESTRICT,
    CONSTRAINT firearm_valuations_amount_check CHECK (
        (amount_cents IS NOT NULL AND amount_cents >= 0) OR
        (amount_cents IS NULL AND corrects_valuation_id IS NOT NULL)
    ),
    CONSTRAINT firearm_valuations_basis_check CHECK (
        basis IN ('owner_estimate', 'professional_appraisal', 'market_comparison', 'insurer_agreed')
    ),
    CONSTRAINT firearm_valuations_date_check CHECK (valued_on REGEXP BINARY '^[0-9]{4}-[0-9]{2}-[0-9]{2}$')
) ENGINE=InnoDB DEFAULT CHARACTER SET=utf8mb4 COLLATE=utf8mb4_bin;

-- +goose StatementBegin
CREATE TRIGGER firearm_profile_versions_prevent_update
BEFORE UPDATE ON firearm_profile_versions
FOR EACH ROW
BEGIN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'firearm profile versions are immutable';
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER firearm_profile_versions_prevent_delete
BEFORE DELETE ON firearm_profile_versions
FOR EACH ROW
BEGIN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'firearm profile versions are immutable';
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER firearm_valuations_prevent_update
BEFORE UPDATE ON firearm_valuations
FOR EACH ROW
BEGIN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'firearm valuations are immutable';
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER firearm_valuations_prevent_delete
BEFORE DELETE ON firearm_valuations
FOR EACH ROW
BEGIN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'firearm valuations are immutable';
END;
-- +goose StatementEnd

ALTER TABLE report_runs
    DROP CONSTRAINT report_runs_kind_check,
    MODIFY COLUMN book_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NULL,
    ADD CONSTRAINT report_runs_kind_check CHECK (
        report_kind IN ('bound_book', 'barcode_labels', 'collection_inventory', 'insurance_inventory')
    ),
    ADD CONSTRAINT report_runs_book_scope_check CHECK (book_id IS NOT NULL OR report_kind = 'insurance_inventory');

-- +goose Down
-- +goose StatementBegin
BEGIN NOT ATOMIC
    IF EXISTS (SELECT 1 FROM firearm_profile_versions)
        OR EXISTS (SELECT 1 FROM firearm_valuations)
        OR EXISTS (SELECT 1 FROM report_runs WHERE report_kind = 'insurance_inventory') THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'valuation, condition, or insurance report records exist; refusing to drop them';
    END IF;
END;
-- +goose StatementEnd

ALTER TABLE report_runs
    DROP CONSTRAINT report_runs_book_scope_check,
    DROP CONSTRAINT report_runs_kind_check,
    MODIFY COLUMN book_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    ADD CONSTRAINT report_runs_kind_check CHECK (report_kind IN ('bound_book', 'barcode_labels', 'collection_inventory'));

DROP TABLE firearm_valuations;
DROP TABLE firearm_profile_versions;
