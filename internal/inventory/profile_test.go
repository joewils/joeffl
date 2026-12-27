package inventory

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/joewils/joeffl/internal/auditlog"
	"github.com/joewils/joeffl/internal/organizations"
)

func ptr[T any](value T) *T { return &value }

func recordTestValue(t *testing.T, service *Service, recordID string, cents int64, valuedOn string) Valuation {
	t.Helper()
	valuation, err := service.RecordValuation(context.Background(), ValuationInput{
		RecordID: recordID, AmountCents: &cents, Basis: "owner_estimate", ValuedOn: valuedOn,
	})
	if err != nil {
		t.Fatalf("record value %d: %v", cents, err)
	}
	return valuation
}

func assertCurrentValue(t *testing.T, service *Service, recordID string, want *int64) {
	t.Helper()
	record, err := service.RecordByID(context.Background(), recordID)
	if err != nil {
		t.Fatalf("load record: %v", err)
	}
	switch {
	case want == nil && record.CurrentValue != nil:
		t.Fatalf("expected no current value, got %#v", record.CurrentValue)
	case want != nil && (record.CurrentValue == nil || *record.CurrentValue.AmountCents != *want):
		t.Fatalf("expected current value %d, got %#v", *want, record.CurrentValue)
	}
}

func TestGuestsNeverReceiveFinancialDetailsOrNotes(t *testing.T) {
	ctx := context.Background()
	manager := inventoryTestManager(t)
	store := provisionInventoryTenant(t, manager, firstOrganizationID, "financial-privacy")
	defer store.Close()
	owner, _ := NewService(store, ownerID, organizations.RoleOwner)
	book, contact := createRecordFixtures(t, owner)
	record, err := owner.Acquire(ctx, AcquisitionInput{
		BookID: book.ID, SerialNumber: "PRICE-1", Manufacturer: "Colt", Model: "Python", Caliber: ".357",
		FirearmType: "Revolver", AcquisitionDate: "2026-08-01", AcquisitionContactID: contact.ID,
		PurchasePriceCents: ptr(int64(150000)),
	})
	if err != nil {
		t.Fatal(err)
	}
	recordTestValue(t, owner, record.ID, 200000, "2026-08-02")
	if _, err := owner.UpdateProfile(ctx, ProfileInput{
		RecordID: record.ID, ConditionGrade: ptr(ConditionGrade("good")), Notes: ptr("Worth more than it looks"),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Dispose(ctx, DispositionInput{
		RecordID: record.ID, DispositionDate: "2026-08-03", DispositionContactID: contact.ID, SalePriceCents: ptr(int64(175000)),
	}); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		role    organizations.Role
		visible bool
	}{{organizations.RoleAdmin, true}, {organizations.RoleCollaborator, true}, {organizations.RoleGuest, false}} {
		t.Run(string(test.role), func(t *testing.T) {
			service, err := NewService(store, ownerID, test.role)
			if err != nil {
				t.Fatal(err)
			}
			check := func(source string, got Record) {
				t.Helper()
				if (got.PurchasePriceCents != nil) != test.visible {
					t.Errorf("%s purchase price visible=%t, want %t", source, got.PurchasePriceCents != nil, test.visible)
				}
			}
			current, err := service.RecordByID(ctx, record.ID)
			if err != nil {
				t.Fatal(err)
			}
			check("record", current)
			if (current.SalePriceCents != nil) != test.visible || (current.CurrentValue != nil) != test.visible || (current.Profile.Notes != "") != test.visible {
				t.Errorf("unexpected record disclosure: %#v", current)
			}
			if current.Profile.ConditionGrade != "good" {
				t.Errorf("condition should be visible to members, got %#v", current.Profile)
			}
			page, err := service.SearchRecords(ctx, InventoryQuery{Status: "all"})
			if err != nil || len(page.Records) != 1 {
				t.Fatalf("search: page=%#v error=%v", page, err)
			}
			check("search", page.Records[0])
			if (page.Records[0].CurrentValue != nil) != test.visible {
				t.Error("search value visibility differs from record")
			}
			history, err := service.RecordHistory(ctx, record.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, version := range history {
				check("history", version.Record)
			}
			bounded, err := service.RecordHistoryPage(ctx, record.ID, 1, 10)
			if err != nil {
				t.Fatal(err)
			}
			for _, version := range bounded.Records {
				check("history page", version.Record)
			}
			profiles, err := service.ProfileHistory(ctx, record.ID)
			if err != nil || len(profiles) != 1 || (profiles[0].Notes != "") != test.visible {
				t.Errorf("profile history=%#v error=%v", profiles, err)
			}
			_, valuesErr := service.ValuationHistory(ctx, record.ID)
			_, filterErr := service.SearchRecords(ctx, InventoryQuery{MissingValue: true})
			if errors.Is(valuesErr, ErrForbidden) == test.visible || errors.Is(filterErr, ErrForbidden) == test.visible {
				t.Errorf("valuation history error=%v filter error=%v, visible=%t", valuesErr, filterErr, test.visible)
			}
		})
	}
	guest, _ := NewService(store, ownerID, organizations.RoleGuest)
	if _, err := guest.UpdateProfile(ctx, ProfileInput{RecordID: record.ID, ExpectedVersion: 1, Notes: ptr("x")}); !errors.Is(err, ErrForbidden) {
		t.Errorf("guest profile write error=%v", err)
	}
	if _, err := guest.RecordValuation(ctx, ValuationInput{RecordID: record.ID, AmountCents: ptr(int64(1)), Basis: "owner_estimate", ValuedOn: "2026-08-02"}); !errors.Is(err, ErrForbidden) {
		t.Errorf("guest valuation write error=%v", err)
	}
}

func TestProfileUpdatesKeepOmittedFieldsAndStayOutOfRegulatedHistory(t *testing.T) {
	ctx := context.Background()
	manager := inventoryTestManager(t)
	store := provisionInventoryTenant(t, manager, firstOrganizationID, "profile")
	defer store.Close()
	service, _ := NewService(store, ownerID, organizations.RoleOwner)
	book, contact := createRecordFixtures(t, service)
	record := acquireQueryRecord(t, service, book.ID, contact.ID, "PROFILE-1", "Ruger", "10/22", "2026-08-01")
	const secret = "Kept behind the \u00e9tag\u00e8re"

	first, err := service.UpdateProfile(ctx, ProfileInput{
		RecordID: record.ID, ConditionGrade: ptr(ConditionGrade("very_good")),
		ConditionNotes: ptr("Light wear\r\non the stock "), Notes: ptr(secret),
	})
	if err != nil || first.Version != 1 || first.ConditionNotes != "Light wear\non the stock" {
		t.Fatalf("first profile=%#v error=%v", first, err)
	}
	second, err := service.UpdateProfile(ctx, ProfileInput{RecordID: record.ID, ExpectedVersion: 1, ConditionGrade: ptr(ConditionGrade("good"))})
	if err != nil || second.Notes != secret || second.ConditionNotes != first.ConditionNotes {
		t.Fatalf("omitted fields changed: profile=%#v error=%v", second, err)
	}
	if _, err := service.UpdateProfile(ctx, ProfileInput{RecordID: record.ID, ExpectedVersion: 1, Notes: ptr("stale")}); !errors.Is(err, ErrInventoryConflict) {
		t.Fatalf("stale update error=%v", err)
	}
	for name, input := range map[string]ProfileInput{
		"unchanged":  {ConditionGrade: ptr(ConditionGrade("good"))},
		"bad grade":  {ConditionGrade: ptr(ConditionGrade("mint"))},
		"long notes": {Notes: ptr(strings.Repeat("\u00e9", maxProfileNotes+1))},
	} {
		input.RecordID, input.ExpectedVersion = record.ID, 2
		if _, err := service.UpdateProfile(ctx, input); err == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}
	if _, err := service.UpdateProfile(ctx, ProfileInput{RecordID: record.ID, ExpectedVersion: 2, Notes: ptr(strings.Repeat("\u00e9", maxProfileNotes))}); err != nil {
		t.Errorf("notes at the character limit: %v", err)
	}
	recordTestValue(t, service, record.ID, 50000, "2026-08-02")

	current, err := service.RecordByID(ctx, record.ID)
	if err != nil || current.Version != 1 {
		t.Fatalf("value or notes created a regulated version: %#v error=%v", current, err)
	}
	clone, err := service.CloneTemplate(ctx, record.ID)
	if err != nil || clone.PurchasePriceCents != nil {
		t.Fatalf("clone=%#v error=%v", clone, err)
	}
	var leaked int
	if err := store.DB().QueryRow(`
		SELECT COUNT(*) FROM audit_events
		WHERE organization_id = ? AND (payload LIKE '%50000%' OR payload LIKE '%Kept behind%' OR payload LIKE '%Light wear%')
	`, store.OrganizationID()).Scan(&leaked); err != nil || leaked != 0 {
		t.Fatalf("audit payloads contain private details: count=%d error=%v", leaked, err)
	}
	if _, err := auditlog.Verify(ctx, store.DB(), store.OrganizationID()); err != nil {
		t.Fatalf("verify audit chain: %v", err)
	}
	for _, statement := range []string{
		"UPDATE firearm_profile_versions SET notes = 'x' WHERE organization_id = ?",
		"DELETE FROM firearm_profile_versions WHERE organization_id = ?",
		"UPDATE firearm_valuations SET amount_cents = 1 WHERE organization_id = ?",
		"DELETE FROM firearm_valuations WHERE organization_id = ?",
	} {
		if _, err := store.DB().Exec(statement, store.OrganizationID()); err == nil {
			t.Errorf("expected immutable history to reject %q", statement)
		}
	}
}

func TestCurrentValueFollowsDatesCorrectionsAndWithdrawals(t *testing.T) {
	ctx := context.Background()
	manager := inventoryTestManager(t)
	store := provisionInventoryTenant(t, manager, firstOrganizationID, "values")
	defer store.Close()
	service, _ := NewService(store, ownerID, organizations.RoleOwner)
	book, contact := createRecordFixtures(t, service)
	record := acquireQueryRecord(t, service, book.ID, contact.ID, "VALUE-1", "Ruger", "10/22", "2026-08-01")
	other := acquireQueryRecord(t, service, book.ID, contact.ID, "VALUE-2", "Ruger", "10/22", "2026-08-01")

	newest := recordTestValue(t, service, record.ID, 90000, "2026-08-10")
	recordTestValue(t, service, record.ID, 40000, "2020-01-01")
	assertCurrentValue(t, service, record.ID, ptr(int64(90000)))
	sameDay := recordTestValue(t, service, record.ID, 95000, "2026-08-10")
	assertCurrentValue(t, service, record.ID, ptr(int64(95000)))

	if _, err := service.RecordValuation(ctx, ValuationInput{RecordID: record.ID, CorrectsValuationID: sameDay.ID, Withdraw: true}); err != nil {
		t.Fatalf("withdraw value: %v", err)
	}
	assertCurrentValue(t, service, record.ID, ptr(int64(90000)))
	if _, err := service.RecordValuation(ctx, ValuationInput{
		RecordID: record.ID, AmountCents: ptr(int64(30000)), Basis: "owner_estimate", ValuedOn: "2019-01-01", CorrectsValuationID: newest.ID,
	}); err != nil {
		t.Fatalf("correct value: %v", err)
	}
	assertCurrentValue(t, service, record.ID, ptr(int64(40000)))
	if _, err := service.RecordValuation(ctx, ValuationInput{RecordID: record.ID, CorrectsValuationID: newest.ID, Withdraw: true}); !errors.Is(err, ErrInventoryConflict) {
		t.Fatalf("second correction error=%v", err)
	}
	if _, err := service.RecordValuation(ctx, ValuationInput{RecordID: other.ID, CorrectsValuationID: sameDay.ID, Withdraw: true}); !errors.Is(err, ErrValuationNotFound) {
		t.Fatalf("cross-firearm correction error=%v", err)
	}
	history, err := service.ValuationHistory(ctx, record.ID)
	if err != nil || len(history) != 5 {
		t.Fatalf("history length=%d error=%v", len(history), err)
	}

	page, err := service.SearchRecords(ctx, InventoryQuery{MissingValue: true})
	if err != nil || page.TotalItems != 1 || page.Records[0].ID != other.ID {
		t.Fatalf("missing-value filter=%#v error=%v", page, err)
	}
	only := recordTestValue(t, service, other.ID, 0, "2026-08-10")
	assertCurrentValue(t, service, other.ID, ptr(int64(0)))
	if _, err := service.RecordValuation(ctx, ValuationInput{RecordID: other.ID, CorrectsValuationID: only.ID, Withdraw: true}); err != nil {
		t.Fatal(err)
	}
	assertCurrentValue(t, service, other.ID, nil)
	if page, err = service.SearchRecords(ctx, InventoryQuery{MissingValue: true}); err != nil || page.TotalItems != 1 {
		t.Fatalf("withdrawn value still counts as recorded: %#v error=%v", page, err)
	}

	valid := ValuationInput{RecordID: record.ID, AmountCents: ptr(int64(1)), Basis: "owner_estimate", ValuedOn: "2026-08-10"}
	for name, change := range map[string]func(*ValuationInput){
		"missing amount":     func(input *ValuationInput) { input.AmountCents = nil },
		"negative":           func(input *ValuationInput) { input.AmountCents = ptr(int64(-1)) },
		"too large":          func(input *ValuationInput) { input.AmountCents = ptr(MaxValuationCents + 1) },
		"unknown basis":      func(input *ValuationInput) { input.Basis = "guess" },
		"future date":        func(input *ValuationInput) { input.ValuedOn = "2999-01-01" },
		"appraiser required": func(input *ValuationInput) { input.Basis = basisProfessionalAppraisal },
		"unknown document":   func(input *ValuationInput) { input.DocumentID = record.ID },
		"withdraw nothing":   func(input *ValuationInput) { input.AmountCents, input.Withdraw = nil, true },
	} {
		input := valid
		change(&input)
		if _, err := service.RecordValuation(ctx, input); err == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}
}

func TestProfilesAndValuesAreTenantBoundAndSerializeEdits(t *testing.T) {
	ctx := context.Background()
	manager := inventoryTestManager(t)
	firstStore := provisionInventoryTenant(t, manager, firstOrganizationID, "first-details")
	defer firstStore.Close()
	secondStore := provisionInventoryTenant(t, manager, secondOrganizationID, "second-details")
	defer secondStore.Close()
	first, _ := NewService(firstStore, ownerID, organizations.RoleOwner)
	second, _ := NewService(secondStore, ownerID, organizations.RoleOwner)
	book, contact := createRecordFixtures(t, first)
	record := acquireQueryRecord(t, first, book.ID, contact.ID, "TENANT-1", "Ruger", "10/22", "2026-08-01")
	recordTestValue(t, first, record.ID, 1000, "2026-08-02")

	if _, err := second.UpdateProfile(ctx, ProfileInput{RecordID: record.ID, Notes: ptr("x")}); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("cross-tenant profile error=%v", err)
	}
	if _, err := second.RecordValuation(ctx, ValuationInput{RecordID: record.ID, AmountCents: ptr(int64(1)), Basis: "owner_estimate", ValuedOn: "2026-08-02"}); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("cross-tenant valuation error=%v", err)
	}
	if history, err := second.ValuationHistory(ctx, record.ID); err != nil || len(history) != 0 {
		t.Fatalf("cross-tenant history=%#v error=%v", history, err)
	}

	var group sync.WaitGroup
	results := make([]error, 2)
	for index := range results {
		group.Add(1)
		go func() {
			defer group.Done()
			_, results[index] = first.UpdateProfile(ctx, ProfileInput{RecordID: record.ID, Notes: ptr(strings.Repeat("n", index+1))})
		}()
	}
	group.Wait()
	if (results[0] == nil) == (results[1] == nil) || !errors.Is(errors.Join(results...), ErrInventoryConflict) {
		t.Fatalf("expected one save and one conflict, got %v", results)
	}
}
