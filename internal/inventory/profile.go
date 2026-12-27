package inventory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	platformdb "github.com/joewils/joeffl/internal/platform/database"
)

const (
	maxConditionNotes  = 2000
	maxProfileNotes    = 4000
	maxValuationSource = 200
	// MaxValuationCents keeps collection totals well inside int64.
	MaxValuationCents int64 = 100_000_000_00

	// Fixed-width fractions keep stored timestamps sortable as text.
	detailTimeFormat = "2006-01-02T15:04:05.000000Z"
	detailBatchSize  = 500
)

var (
	ErrValuationNotFound = errors.New("valuation not found")
	ErrDocumentNotFound  = errors.New("linked document not found on this firearm")
)

type ConditionGrade string

// ConditionGrades are plain user-chosen labels, not a formal grading standard.
var ConditionGrades = []ConditionGrade{"new", "excellent", "very_good", "good", "fair", "poor"}

func (grade ConditionGrade) Label() string {
	switch grade {
	case "new":
		return "New"
	case "excellent":
		return "Excellent"
	case "very_good":
		return "Very good"
	case "good":
		return "Good"
	case "fair":
		return "Fair"
	case "poor":
		return "Poor"
	default:
		return ""
	}
}

type ValuationBasis string

const basisProfessionalAppraisal ValuationBasis = "professional_appraisal"

var ValuationBases = []ValuationBasis{"owner_estimate", basisProfessionalAppraisal, "market_comparison", "insurer_agreed"}

func (basis ValuationBasis) Label() string {
	switch basis {
	case "owner_estimate":
		return "Owner estimate"
	case basisProfessionalAppraisal:
		return "Professional appraisal"
	case "market_comparison":
		return "Market comparison"
	case "insurer_agreed":
		return "Agreed with insurer"
	default:
		return ""
	}
}

// Profile is the condition and notes for a firearm. Version 0 means nothing
// has been recorded.
type Profile struct {
	Version         int64
	ConditionGrade  ConditionGrade
	ConditionNotes  string
	Notes           string
	CreatedByUserID string
	CreatedAt       string
}

// ProfileInput replaces only the fields that are set, so a caller that knows
// about one field cannot erase another.
type ProfileInput struct {
	RecordID        string          `json:"record_id"`
	ExpectedVersion int64           `json:"expected_version" jsonschema:"current profile version, or 0 when nothing is recorded"`
	ConditionGrade  *ConditionGrade `json:"condition_grade,omitempty" jsonschema:"new, excellent, very_good, good, fair, poor, or empty to clear; omit to keep"`
	ConditionNotes  *string         `json:"condition_notes,omitempty" jsonschema:"up to 2000 characters; omit to keep"`
	Notes           *string         `json:"notes,omitempty" jsonschema:"up to 4000 characters; omit to keep; earlier versions are retained"`
}

// Valuation is one recorded value. A nil amount withdraws the entry it corrects.
type Valuation struct {
	ID                  string
	FirearmID           string
	AmountCents         *int64
	Basis               ValuationBasis
	ValuedOn            string
	Source              string
	DocumentID          string
	CorrectsValuationID string
	Corrected           bool
	CreatedByUserID     string
	CreatedAt           string
}

type ValuationInput struct {
	RecordID            string         `json:"record_id"`
	AmountCents         *int64         `json:"amount_cents,omitempty" jsonschema:"value in US cents; required unless withdraw is true"`
	Basis               ValuationBasis `json:"basis,omitempty" jsonschema:"owner_estimate, professional_appraisal, market_comparison, or insurer_agreed"`
	ValuedOn            string         `json:"valued_on,omitempty" jsonschema:"date of the valuation, YYYY-MM-DD"`
	Source              string         `json:"source,omitempty" jsonschema:"appraiser or reference; required for a professional appraisal"`
	DocumentID          string         `json:"document_id,omitempty" jsonschema:"optional attachment on the same firearm"`
	CorrectsValuationID string         `json:"corrects_valuation_id,omitempty" jsonschema:"earlier entry this one replaces"`
	Withdraw            bool           `json:"withdraw,omitempty" jsonschema:"remove the corrected entry from use without a replacement"`
}

func (service *Service) UpdateProfile(ctx context.Context, input ProfileInput) (Profile, error) {
	if !service.role.CanWriteInventory() {
		return Profile{}, ErrForbidden
	}
	recordID, err := canonicalUUID(input.RecordID, "firearm record ID")
	if err != nil {
		return Profile{}, err
	}
	tx, commit, rollback, err := platformdb.BeginTransaction(ctx, service.store.DB(), &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Profile{}, fmt.Errorf("begin firearm profile update: %w", err)
	}
	defer rollback()
	organizationID := service.store.OrganizationID()
	if err := lockFirearmRecord(ctx, tx, organizationID, recordID); err != nil {
		return Profile{}, err
	}
	profiles, err := CurrentProfiles(ctx, tx, organizationID, []string{recordID})
	if err != nil {
		return Profile{}, err
	}
	current := profiles[recordID]
	if input.ExpectedVersion != current.Version {
		return Profile{}, ErrInventoryConflict
	}
	next, changed, err := applyProfileInput(current, input)
	if err != nil {
		return Profile{}, err
	}
	if len(changed) == 0 {
		return Profile{}, errors.New("condition and notes are unchanged")
	}
	next.Version = current.Version + 1
	next.CreatedByUserID = service.actorID
	next.CreatedAt = service.now().UTC().Format(detailTimeFormat)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO firearm_profile_versions (
			organization_id, firearm_id, version, condition_grade, condition_notes, notes, created_by_user_id, created_at
		) VALUES (?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?)
	`, organizationID, recordID, next.Version, next.ConditionGrade, next.ConditionNotes, next.Notes,
		next.CreatedByUserID, next.CreatedAt); err != nil {
		if isDuplicateError(err) {
			return Profile{}, ErrInventoryConflict
		}
		return Profile{}, fmt.Errorf("append firearm profile version: %w", err)
	}
	// Audit payloads are permanent, so they name the changed fields without
	// repeating private notes.
	if err := service.appendAudit(ctx, tx, "firearm.profile_updated", "firearm", recordID, map[string]any{
		"version": next.Version, "changed_fields": changed,
	}); err != nil {
		return Profile{}, err
	}
	if err := commit(); err != nil {
		return Profile{}, fmt.Errorf("commit firearm profile update: %w", err)
	}
	return next, nil
}

func (service *Service) ProfileHistory(ctx context.Context, recordID string, pages ...platformdb.Page) ([]Profile, error) {
	recordID, err := canonicalUUID(recordID, "firearm record ID")
	if err != nil {
		return nil, err
	}
	query, err := platformdb.PageQuery(profileSelect+`
		WHERE organization_id = ? AND firearm_id = ?
		ORDER BY version DESC
	`, pages...)
	if err != nil {
		return nil, err
	}
	rows, err := platformdb.Executor(ctx, service.store.DB()).QueryContext(ctx, query, service.store.OrganizationID(), recordID)
	if err != nil {
		return nil, fmt.Errorf("query firearm profile history: %w", err)
	}
	defer rows.Close()
	history := make([]Profile, 0)
	for rows.Next() {
		var firearmID string
		var profile Profile
		if err := scanProfile(rows, &firearmID, &profile); err != nil {
			return nil, fmt.Errorf("scan firearm profile history: %w", err)
		}
		service.redactProfile(&profile)
		history = append(history, profile)
	}
	return history, rows.Err()
}

// RecordValuation appends a value. Setting CorrectsValuationID replaces an
// earlier entry, and Withdraw removes that entry without a replacement.
func (service *Service) RecordValuation(ctx context.Context, input ValuationInput) (Valuation, error) {
	if !service.role.CanWriteInventory() || !service.role.CanViewFinancials() {
		return Valuation{}, ErrForbidden
	}
	valuation, err := service.normalizeValuation(input)
	if err != nil {
		return Valuation{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Valuation{}, fmt.Errorf("generate valuation ID: %w", err)
	}
	valuation.ID = id.String()
	valuation.CreatedByUserID = service.actorID
	valuation.CreatedAt = service.now().UTC().Format(detailTimeFormat)
	tx, commit, rollback, err := platformdb.BeginTransaction(ctx, service.store.DB(), &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Valuation{}, fmt.Errorf("begin firearm valuation: %w", err)
	}
	defer rollback()
	organizationID := service.store.OrganizationID()
	if err := lockFirearmRecord(ctx, tx, organizationID, valuation.FirearmID); err != nil {
		return Valuation{}, err
	}
	if valuation.CorrectsValuationID != "" {
		var basis ValuationBasis
		var valuedOn string
		err := tx.QueryRowContext(ctx, `
			SELECT basis, valued_on FROM firearm_valuations
			WHERE organization_id = ? AND id = ? AND firearm_id = ?
		`, organizationID, valuation.CorrectsValuationID, valuation.FirearmID).Scan(&basis, &valuedOn)
		if errors.Is(err, sql.ErrNoRows) {
			return Valuation{}, ErrValuationNotFound
		}
		if err != nil {
			return Valuation{}, fmt.Errorf("load corrected valuation: %w", err)
		}
		if input.Withdraw {
			valuation.Basis, valuation.ValuedOn = basis, valuedOn
		}
	}
	if valuation.DocumentID != "" {
		var exists bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM documents
				WHERE organization_id = ? AND id = ? AND firearm_id = ? AND deleted_at IS NULL
			)
		`, organizationID, valuation.DocumentID, valuation.FirearmID).Scan(&exists); err != nil {
			return Valuation{}, fmt.Errorf("check valuation document: %w", err)
		}
		if !exists {
			return Valuation{}, ErrDocumentNotFound
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO firearm_valuations (
			organization_id, id, firearm_id, amount_cents, basis, valued_on, source, document_id,
			corrects_valuation_id, created_by_user_id, created_at
		) VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?)
	`, organizationID, valuation.ID, valuation.FirearmID, nullableCents(valuation.AmountCents), valuation.Basis,
		valuation.ValuedOn, valuation.Source, valuation.DocumentID, valuation.CorrectsValuationID,
		valuation.CreatedByUserID, valuation.CreatedAt); err != nil {
		if isDuplicateError(err) {
			return Valuation{}, ErrInventoryConflict
		}
		return Valuation{}, fmt.Errorf("append firearm valuation: %w", err)
	}
	action, payload := "firearm.valuation_recorded", map[string]any{"valuation_id": valuation.ID}
	if valuation.CorrectsValuationID != "" {
		action = "firearm.valuation_corrected"
		payload["corrects_valuation_id"] = valuation.CorrectsValuationID
		payload["withdrawn"] = input.Withdraw
	}
	if err := service.appendAudit(ctx, tx, action, "firearm", valuation.FirearmID, payload); err != nil {
		return Valuation{}, err
	}
	if err := commit(); err != nil {
		return Valuation{}, fmt.Errorf("commit firearm valuation: %w", err)
	}
	return valuation, nil
}

func (service *Service) ValuationHistory(ctx context.Context, recordID string, pages ...platformdb.Page) ([]Valuation, error) {
	if !service.role.CanViewFinancials() {
		return nil, ErrForbidden
	}
	recordID, err := canonicalUUID(recordID, "firearm record ID")
	if err != nil {
		return nil, err
	}
	query, err := platformdb.PageQuery(`
		SELECT valuations.id, valuations.firearm_id, valuations.amount_cents, valuations.basis, valuations.valued_on,
		       COALESCE(valuations.source, ''), COALESCE(valuations.document_id, ''),
		       COALESCE(valuations.corrects_valuation_id, ''), corrections.id IS NOT NULL,
		       valuations.created_by_user_id, valuations.created_at
		FROM firearm_valuations valuations
		LEFT JOIN firearm_valuations corrections
		  ON corrections.organization_id = valuations.organization_id
		 AND corrections.corrects_valuation_id = valuations.id
		WHERE valuations.organization_id = ? AND valuations.firearm_id = ?
		ORDER BY valuations.valued_on DESC, valuations.created_at DESC, valuations.id DESC
	`, pages...)
	if err != nil {
		return nil, err
	}
	rows, err := platformdb.Executor(ctx, service.store.DB()).QueryContext(ctx, query, service.store.OrganizationID(), recordID)
	if err != nil {
		return nil, fmt.Errorf("query firearm valuations: %w", err)
	}
	defer rows.Close()
	history := make([]Valuation, 0)
	for rows.Next() {
		var valuation Valuation
		if err := scanValuation(rows, &valuation); err != nil {
			return nil, fmt.Errorf("scan firearm valuation: %w", err)
		}
		history = append(history, valuation)
	}
	return history, rows.Err()
}

// Guests may see a firearm's condition, but general notes can hold anything,
// so they stay with the people who maintain the record.
func (service *Service) redactProfile(profile *Profile) {
	if !service.role.CanWriteInventory() {
		profile.Notes = ""
	}
}

// attachDetails adds the profile and current value to a page of records using
// a fixed number of queries.
func (service *Service) attachDetails(ctx context.Context, records []Record) error {
	if len(records) == 0 {
		return nil
	}
	ids := make([]string, len(records))
	for index := range records {
		ids[index] = records[index].ID
	}
	executor := platformdb.Executor(ctx, service.store.DB())
	profiles, err := CurrentProfiles(ctx, executor, service.store.OrganizationID(), ids)
	if err != nil {
		return err
	}
	var values map[string]Valuation
	if service.role.CanViewFinancials() {
		values, err = CurrentValuations(ctx, executor, service.store.OrganizationID(), ids)
		if err != nil {
			return err
		}
	}
	for index := range records {
		profile := profiles[records[index].ID]
		service.redactProfile(&profile)
		records[index].Profile = profile
		if value, exists := values[records[index].ID]; exists {
			records[index].CurrentValue = &value
		}
	}
	return nil
}

// FormatUSD formats cents as dollars with thousands separators.
func FormatUSD(cents int64) string {
	sign := ""
	if cents < 0 {
		sign = "-"
	}
	digits := strconv.FormatInt(cents/100, 10)
	digits = strings.TrimPrefix(digits, "-")
	for index := len(digits) - 3; index > 0; index -= 3 {
		digits = digits[:index] + "," + digits[index:]
	}
	remainder := cents % 100
	if remainder < 0 {
		remainder = -remainder
	}
	return fmt.Sprintf("%s$%s.%02d", sign, digits, remainder)
}

type detailQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

const profileSelect = `
	SELECT firearm_id, version, COALESCE(condition_grade, ''), COALESCE(condition_notes, ''),
	       COALESCE(notes, ''), created_by_user_id, created_at
	FROM firearm_profile_versions profiles
`

func scanProfile(scanner recordScanner, firearmID *string, profile *Profile) error {
	return scanner.Scan(firearmID, &profile.Version, &profile.ConditionGrade, &profile.ConditionNotes,
		&profile.Notes, &profile.CreatedByUserID, &profile.CreatedAt)
}

// CurrentProfiles returns the latest profile for each firearm without a role
// check. Callers must confirm that the actor may read notes.
func CurrentProfiles(ctx context.Context, queryer detailQueryer, organizationID string, firearmIDs []string) (map[string]Profile, error) {
	profiles := make(map[string]Profile, len(firearmIDs))
	err := queryDetails(ctx, queryer, organizationID, firearmIDs, func(placeholders string) string {
		return profileSelect + `
			WHERE organization_id = ? AND firearm_id IN (` + placeholders + `)
			  AND version = (
				SELECT MAX(latest.version) FROM firearm_profile_versions latest
				WHERE latest.organization_id = profiles.organization_id AND latest.firearm_id = profiles.firearm_id
			  )`
	}, func(rows *sql.Rows) error {
		var firearmID string
		var profile Profile
		if err := scanProfile(rows, &firearmID, &profile); err != nil {
			return err
		}
		profiles[firearmID] = profile
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("load firearm profiles: %w", err)
	}
	return profiles, nil
}

// CurrentValuations returns each firearm's newest dated value that has not been
// corrected or withdrawn. It has no role check, so callers must confirm that
// the actor may view financial details.
func CurrentValuations(ctx context.Context, queryer detailQueryer, organizationID string, firearmIDs []string) (map[string]Valuation, error) {
	values := make(map[string]Valuation, len(firearmIDs))
	err := queryDetails(ctx, queryer, organizationID, firearmIDs, func(placeholders string) string {
		return `
			SELECT id, firearm_id, amount_cents, basis, valued_on, COALESCE(source, ''), COALESCE(document_id, ''),
			       COALESCE(corrects_valuation_id, ''), FALSE, created_by_user_id, created_at
			FROM (
				SELECT valuations.*, ROW_NUMBER() OVER (
					PARTITION BY valuations.firearm_id
					ORDER BY valuations.valued_on DESC, valuations.created_at DESC, valuations.id DESC
				) AS value_rank
				FROM firearm_valuations valuations
				LEFT JOIN firearm_valuations corrections
				  ON corrections.organization_id = valuations.organization_id
				 AND corrections.corrects_valuation_id = valuations.id
				WHERE valuations.organization_id = ? AND valuations.firearm_id IN (` + placeholders + `)
				  AND valuations.amount_cents IS NOT NULL AND corrections.id IS NULL
			) ranked WHERE value_rank = 1`
	}, func(rows *sql.Rows) error {
		var valuation Valuation
		if err := scanValuation(rows, &valuation); err != nil {
			return err
		}
		values[valuation.FirearmID] = valuation
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("load current firearm values: %w", err)
	}
	return values, nil
}

func scanValuation(scanner recordScanner, valuation *Valuation) error {
	return scanner.Scan(&valuation.ID, &valuation.FirearmID, &valuation.AmountCents, &valuation.Basis,
		&valuation.ValuedOn, &valuation.Source, &valuation.DocumentID, &valuation.CorrectsValuationID,
		&valuation.Corrected, &valuation.CreatedByUserID, &valuation.CreatedAt)
}

func queryDetails(ctx context.Context, queryer detailQueryer, organizationID string, firearmIDs []string,
	query func(placeholders string) string, scan func(*sql.Rows) error) error {
	for batch := range slices.Chunk(firearmIDs, detailBatchSize) {
		args := make([]any, 0, len(batch)+1)
		args = append(args, organizationID)
		for _, id := range batch {
			args = append(args, id)
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(batch)), ",")
		if err := queryDetailBatch(ctx, queryer, query(placeholders), args, scan); err != nil {
			return err
		}
	}
	return nil
}

func queryDetailBatch(ctx context.Context, queryer detailQueryer, query string, args []any, scan func(*sql.Rows) error) error {
	rows, err := queryer.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func applyProfileInput(current Profile, input ProfileInput) (Profile, []string, error) {
	next := current
	changed := make([]string, 0, 3)
	if input.ConditionGrade != nil {
		grade := ConditionGrade(strings.TrimSpace(string(*input.ConditionGrade)))
		if grade != "" && !slices.Contains(ConditionGrades, grade) {
			return Profile{}, nil, errors.New("condition is invalid")
		}
		if grade != current.ConditionGrade {
			changed = append(changed, "condition_grade")
		}
		next.ConditionGrade = grade
	}
	for _, field := range []struct {
		name   string
		label  string
		limit  int
		input  *string
		target *string
	}{
		{"condition_notes", "condition notes", maxConditionNotes, input.ConditionNotes, &next.ConditionNotes},
		{"notes", "notes", maxProfileNotes, input.Notes, &next.Notes},
	} {
		if field.input == nil {
			continue
		}
		value, err := normalizeText(*field.input, field.label, field.limit)
		if err != nil {
			return Profile{}, nil, err
		}
		if value != *field.target {
			changed = append(changed, field.name)
		}
		*field.target = value
	}
	return next, changed, nil
}

func normalizeText(value, label string, limit int) (string, error) {
	// Browsers submit textarea line breaks as CRLF, which would otherwise
	// count twice against the limit shown in the form.
	value = strings.TrimSpace(strings.ReplaceAll(value, "\r\n", "\n"))
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return "", fmt.Errorf("%s must be valid text", label)
	}
	if utf8.RuneCountInString(value) > limit {
		return "", fmt.Errorf("%s must not exceed %d characters", label, limit)
	}
	return value, nil
}

func (service *Service) normalizeValuation(input ValuationInput) (Valuation, error) {
	recordID, err := canonicalUUID(input.RecordID, "firearm record ID")
	if err != nil {
		return Valuation{}, err
	}
	valuation := Valuation{FirearmID: recordID}
	if input.CorrectsValuationID != "" {
		if valuation.CorrectsValuationID, err = canonicalUUID(input.CorrectsValuationID, "corrected valuation ID"); err != nil {
			return Valuation{}, err
		}
	}
	if input.Withdraw {
		if valuation.CorrectsValuationID == "" {
			return Valuation{}, errors.New("choose the valuation to withdraw")
		}
		if input.AmountCents != nil {
			return Valuation{}, errors.New("a withdrawn valuation must not include an amount")
		}
		return valuation, nil
	}
	if input.AmountCents == nil {
		return Valuation{}, errors.New("value is required")
	}
	if *input.AmountCents < 0 || *input.AmountCents > MaxValuationCents {
		return Valuation{}, errors.New("value must be between $0 and $100,000,000")
	}
	valuation.AmountCents = input.AmountCents
	if !slices.Contains(ValuationBases, input.Basis) {
		return Valuation{}, errors.New("valuation basis is invalid")
	}
	valuation.Basis = input.Basis
	valuation.ValuedOn = strings.TrimSpace(input.ValuedOn)
	date, err := time.Parse("2006-01-02", valuation.ValuedOn)
	if err != nil {
		return Valuation{}, errors.New("enter the date of the valuation")
	}
	// Allow today's date in time zones ahead of UTC.
	if date.After(service.now().UTC().Add(14 * time.Hour)) {
		return Valuation{}, errors.New("valuation date must not be in the future")
	}
	if valuation.Source, err = normalizeText(input.Source, "valuation source", maxValuationSource); err != nil {
		return Valuation{}, err
	}
	if valuation.Basis == basisProfessionalAppraisal && valuation.Source == "" {
		return Valuation{}, errors.New("a professional appraisal requires the appraiser or source")
	}
	if input.DocumentID != "" {
		if valuation.DocumentID, err = canonicalUUID(input.DocumentID, "document ID"); err != nil {
			return Valuation{}, err
		}
	}
	return valuation, nil
}
