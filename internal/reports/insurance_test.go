package reports

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/joewils/joeffl/internal/inventory"
	"github.com/joewils/joeffl/internal/organizations"
	"github.com/joewils/joeffl/internal/platform/database/dbtest"
	"github.com/phpdave11/gofpdf"
)

type fakePhotos map[string][]byte

func (photos fakePhotos) ReadPhoto(_ context.Context, id string) ([]byte, error) {
	if content, exists := photos[id]; exists {
		return content, nil
	}
	return nil, errors.New("object missing")
}

// testPhoto is red on the left and blue on the right.
func testPhoto(width, height int) *image.RGBA {
	photo := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			shade := color.RGBA{R: 220, A: 255}
			if x >= width/2 {
				shade = color.RGBA{B: 220, A: 255}
			}
			photo.SetRGBA(x, y, shade)
		}
	}
	return photo
}

func encodeTestJPEG(t *testing.T, photo image.Image, orientation uint16) []byte {
	t.Helper()
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, photo, nil); err != nil {
		t.Fatal(err)
	}
	if orientation == 0 {
		return encoded.Bytes()
	}
	exif := append([]byte("Exif\x00\x00MM\x00\x2A\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01"), byte(orientation>>8), byte(orientation), 0, 0)
	exif = append(exif, []byte("\x00\x00\x00\x00GPS-SECRET")...)
	segment := binary.BigEndian.AppendUint16([]byte{0xFF, 0xE1}, uint16(len(exif)+2))
	segment = append(segment, exif...)
	return append(append(append([]byte{}, encoded.Bytes()[:2]...), segment...), encoded.Bytes()[2:]...)
}

func isRed(shade color.Color) bool {
	red, _, blue, _ := shade.RGBA()
	return red > blue
}

func TestReportPhotosAreShrunkUprightAndStripped(t *testing.T) {
	// The value is whether red lands at the top-left, then the bottom-right.
	for orientation, want := range map[uint16][2]bool{1: {true, false}, 3: {false, true}, 6: {true, false}, 8: {false, true}} {
		photo, err := prepareReportPhoto(encodeTestJPEG(t, testPhoto(1600, 900), orientation))
		if err != nil {
			t.Fatalf("orientation %d: %v", orientation, err)
		}
		wantWidth, wantHeight := photoLongEdge, photoLongEdge*9/16
		if orientation >= 5 {
			wantWidth, wantHeight = wantHeight, wantWidth
		}
		if photo.width != wantWidth || photo.height != wantHeight {
			t.Errorf("orientation %d size=%dx%d", orientation, photo.width, photo.height)
		}
		decoded, err := jpeg.Decode(bytes.NewReader(photo.content))
		if err != nil {
			t.Fatal(err)
		}
		if got := [2]bool{isRed(decoded.At(5, 5)), isRed(decoded.At(wantWidth-6, wantHeight-6))}; got != want {
			t.Errorf("orientation %d corners=%v, want %v", orientation, got, want)
		}
		if bytes.Contains(photo.content, []byte("GPS-SECRET")) {
			t.Errorf("orientation %d kept the original metadata", orientation)
		}
	}
	var transparent bytes.Buffer
	if err := png.Encode(&transparent, image.NewNRGBA(image.Rect(0, 0, 3, 7))); err != nil {
		t.Fatal(err)
	}
	photo, err := prepareReportPhoto(transparent.Bytes())
	if err != nil || photo.width != 3 || photo.height != 7 {
		t.Fatalf("small PNG=%#v error=%v", photo, err)
	}
	decoded, _ := jpeg.Decode(bytes.NewReader(photo.content))
	if red, _, _, _ := decoded.At(1, 3).RGBA(); red < 0xF000 {
		t.Error("transparent PNG should have a white background")
	}
	huge := append([]byte{}, transparent.Bytes()...)
	binary.BigEndian.PutUint32(huge[16:], 50_000)
	binary.BigEndian.PutUint32(huge[20:], 50_000)
	for name, content := range map[string][]byte{
		"declared size": huge, "not an image": []byte("%PDF-1.7"), "truncated": encodeTestJPEG(t, testPhoto(64, 64), 0)[:400], "empty": nil,
	} {
		if _, err := prepareReportPhoto(content); err == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}
	for length := range 40 {
		jpegOrientation(encodeTestJPEG(t, testPhoto(8, 8), 6)[:length])
	}
}

func insertTestDocument(t *testing.T, fixture reportsFixture, firearmID, filename, contentType, createdAt string) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := fixture.store.DB().Exec(`
		INSERT INTO documents (organization_id, id, firearm_id, original_filename, content_type, byte_size,
			content_sha256, storage_key, uploaded_by_user_id, created_at, retention_until)
		VALUES (?, ?, ?, ?, ?, 1, REPEAT('x', 32), ?, ?, ?, '9999-12-31T23:59:59Z')
	`, fixture.store.OrganizationID(), id, firearmID, filename, contentType, id, reportsOwnerID, createdAt); err != nil {
		t.Fatalf("insert test document: %v", err)
	}
	return id
}

func TestInsuranceReportCoversTheWholeCollection(t *testing.T) {
	ctx := context.Background()
	fixture := newReportsFixture(t, 4)
	owner, _ := inventory.NewService(fixture.store, reportsOwnerID, organizations.RoleOwner)
	licenses, err := owner.ListLicenses(ctx)
	if err != nil {
		t.Fatal(err)
	}
	second, err := owner.CreateBook(ctx, inventory.BookInput{LicenseID: licenses[0].ID, DisplayName: "Zweites Buch", Category: inventory.BookLongGun})
	if err != nil {
		t.Fatal(err)
	}
	price, value, old := int64(50000), int64(75050), int64(10000)
	rifle, err := owner.Acquire(ctx, inventory.AcquisitionInput{
		BookID: second.ID, SerialNumber: "\u0416-77", Manufacturer: "\u0418\u0436\u043C\u0430\u0448", Model: "\u00C9lite \U0001F600", Caliber: "7.62", FirearmType: "Rifle",
		AcquisitionDate: "2020-01-01", AcquisitionContactID: fixture.contact.ID, PurchasePriceCents: &price,
	})
	if err != nil {
		t.Fatal(err)
	}
	stolen, disposed, corrupt := fixture.records[0], fixture.records[1], fixture.records[2]
	for _, input := range []inventory.ValuationInput{
		{RecordID: rifle.ID, AmountCents: &value, Basis: "professional_appraisal", ValuedOn: "2026-08-27", Source: "Smith Appraisals"},
		{RecordID: stolen.ID, AmountCents: &old, Basis: "owner_estimate", ValuedOn: "2015-01-01"},
		{RecordID: disposed.ID, AmountCents: &value, Basis: "owner_estimate", ValuedOn: "2026-08-27"},
	} {
		if _, err := owner.RecordValuation(ctx, input); err != nil {
			t.Fatal(err)
		}
	}
	conditionNotes, notes := strings.Repeat("W\u00FCrttemberg stock wear. ", 80), "PRIVATE NOTE"
	if _, err := owner.UpdateProfile(ctx, inventory.ProfileInput{RecordID: rifle.ID, ConditionNotes: &conditionNotes, Notes: &notes}); err != nil {
		t.Fatal(err)
	}
	possession, err := owner.CurrentPossession(ctx, stolen.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.ChangePossession(ctx, inventory.ChangePossessionInput{RecordID: stolen.ID, ExpectedVersion: possession.Version, Status: inventory.PossessionStolen}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Dispose(ctx, inventory.DispositionInput{RecordID: disposed.ID, DispositionDate: "2026-08-28", DispositionContactID: fixture.contact.ID}); err != nil {
		t.Fatal(err)
	}
	insertTestDocument(t, fixture, rifle.ID, "old.jpg", "image/jpeg", "2026-08-01T00:00:00.000000Z")
	newest := insertTestDocument(t, fixture, rifle.ID, "new.jpg", "image/jpeg", "2026-08-02T00:00:00.000000Z")
	insertTestDocument(t, fixture, rifle.ID, "receipt.pdf", "application/pdf", "2026-08-03T00:00:00.000000Z")
	corruptPhoto := insertTestDocument(t, fixture, corrupt.ID, "corrupt.jpg", "image/jpeg", "2026-08-01T00:00:00.000000Z")
	fixture.service.WithPhotos(fakePhotos{newest: encodeTestJPEG(t, testPhoto(1200, 900), 6), corruptPhoto: []byte("broken")})

	report, err := fixture.service.loadInsuranceReport(ctx, "", reportOptions{IncludePhotos: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Records) != 4 || report.TotalValue.Cents != value+old || report.TotalValue.Missing != 2 ||
		report.TotalPurchase.Cents != price || report.TotalPurchase.Missing != 3 || report.Flagged != 1 || report.Scope != "All books" {
		t.Fatalf("unexpected totals: %#v", report)
	}
	for _, record := range report.Records {
		if record.ID == disposed.ID {
			t.Error("disposed firearm is listed")
		}
		if record.ID == rifle.ID && (record.PhotoDocumentID != newest || len(record.Attachments) != 3) {
			t.Errorf("attachments=%v photo=%s, want newest image %s", record.Attachments, record.PhotoDocumentID, newest)
		}
		pdf := gofpdf.New("P", "mm", "Letter", "")
		pdf.AddUTF8FontFromBytes(pdfFont, "", reportFont)
		pdf.SetFont(pdfFont, "", 8.5)
		var printed strings.Builder
		for _, field := range insuranceFields(pdf, report, record, 90) {
			printed.WriteString(field.label + " " + strings.Join(field.lines, " ") + "\n")
		}
		if strings.Contains(printed.String(), notes) || strings.Contains(printed.String(), "Location") {
			t.Errorf("report disclosed private notes or location: %s", printed.String())
		}
		if stale := strings.Contains(printed.String(), "may be out of date"); stale != (record.ID == stolen.ID) {
			t.Errorf("stale marker=%t for %s", stale, record.SerialNumber)
		}
	}

	run, err := fixture.service.RequestInsuranceReport(ctx, "", true, false)
	if err != nil || run.BookName != "All books" {
		t.Fatalf("request run=%#v error=%v", run, err)
	}
	artifact, err := fixture.service.ProcessReport(ctx, run.ID)
	if err != nil || artifact.RowCount != 4 || !bytes.HasPrefix(artifact.Content, []byte("%PDF")) || artifact.Filename != "insurance_inventory-all-books.pdf" {
		t.Fatalf("artifact=%#v error=%v", artifact.ReportRun, err)
	}
	stored, err := fixture.service.ReportArtifactByID(ctx, run.ID)
	if err != nil || stored.BookID != "" || stored.BookName != "All books" || !bytes.Equal(stored.Content, artifact.Content) {
		t.Fatalf("stored artifact=%#v error=%v", stored.ReportRun, err)
	}
	if status, err := fixture.service.ReportStatus(ctx, run.ID); err != nil || status.BookName != "All books" {
		t.Fatalf("status=%#v error=%v", status, err)
	}
	if runs, err := fixture.service.ListReports(ctx); err != nil || len(runs) != 1 {
		t.Fatalf("listed runs=%#v error=%v", runs, err)
	}
	var usedPhotos string
	if err := fixture.store.DB().QueryRow(`
		SELECT JSON_EXTRACT(payload, '$.photo_document_ids') FROM audit_events
		WHERE organization_id = ? AND action = 'report.completed' AND subject_id = ?
	`, fixture.store.OrganizationID(), run.ID).Scan(&usedPhotos); err != nil || !strings.Contains(usedPhotos, newest) || strings.Contains(usedPhotos, corruptPhoto) {
		t.Fatalf("audited photos=%s error=%v", usedPhotos, err)
	}

	single, err := fixture.service.loadInsuranceReport(ctx, second.ID, reportOptions{IncludeLocation: true})
	if err != nil || len(single.Records) != 1 || single.Scope != "Zweites Buch" {
		t.Fatalf("single-book report=%#v error=%v", single, err)
	}
}

func TestInsuranceReportLimitsAndPermissions(t *testing.T) {
	ctx := context.Background()
	fixture := newReportsFixture(t, 1)
	collaborator, _ := NewService(fixture.store, reportsOwnerID, organizations.RoleCollaborator)
	if _, err := collaborator.RequestInsuranceReport(ctx, "", false, false); !errors.Is(err, ErrForbidden) {
		t.Fatalf("collaborator error=%v", err)
	}
	if _, err := fixture.service.RequestBoundBookReport(ctx, "", "csv"); err == nil {
		t.Fatal("bound-book reports still require a book")
	}
	other := provisionReportsTenant(t, fixture.manager, secondReportsOrganizationID, "other-reports")
	defer other.Close()
	otherService, _ := NewService(other, reportsOwnerID, organizations.RoleOwner)
	if _, err := otherService.RequestInsuranceReport(ctx, fixture.book.ID, false, false); err == nil {
		t.Fatal("another collection's book was accepted")
	}
	if report, err := otherService.loadInsuranceReport(ctx, "", reportOptions{}); err != nil || len(report.Records) != 0 {
		t.Fatalf("cross-collection report=%#v error=%v", report, err)
	}

	run, err := fixture.service.RequestInsuranceReport(ctx, "", true, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.ProcessReport(ctx, run.ID); !errors.Is(err, errPhotosUnavailable) {
		t.Fatalf("photos without storage error=%v", err)
	}
	report := insuranceReport{IncludesPhotos: true, Records: []insuranceRecord{{PhotoDocumentID: "large"}}}
	fixture.service.WithPhotos(fakePhotos{"large": encodeTestJPEG(t, testPhoto(400, 400), 0)})
	if err := fixture.service.loadInsurancePhotos(ctx, &report, 100); !errors.Is(err, ErrReportTooLarge) {
		t.Fatalf("oversized photos error=%v", err)
	}
	if limit, err := fixture.service.insuranceReportLimit(ctx); err != nil || limit < 1<<20 {
		t.Fatalf("report limit=%d error=%v", limit, err)
	}

	dbtest.SetOrganizationPlan(t, fixture.manager.Control(), fixture.store.OrganizationID(), "starter")
	if _, err := fixture.service.RequestInsuranceReport(ctx, "", false, false); !errors.Is(err, ErrPlanUnavailable) {
		t.Fatalf("Starter error=%v", err)
	}

	total := moneyTotal{Cents: math.MaxInt64 - 1}
	amount := int64(2)
	if total.add(&amount); !total.Overflow {
		t.Error("overflow was not detected")
	}
	content, err := encodeInsurancePDF(insuranceReport{Records: []insuranceRecord{{
		Manufacturer: strings.Repeat("W", 300), Profile: inventory.Profile{ConditionNotes: strings.Repeat("W", 9000)},
	}}})
	if err != nil || len(content) == 0 {
		t.Fatalf("an entry longer than a page failed: %v", err)
	}
}
