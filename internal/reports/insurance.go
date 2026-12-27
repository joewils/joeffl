package reports

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/joewils/joeffl/internal/inventory"
	"github.com/phpdave11/gofpdf"
)

const (
	insuranceInventoryKind   = "insurance_inventory"
	InsuranceInventoryFormat = "joelog-insurance-inventory-v1"
	insuranceDisclaimer      = "Values are supplied by the owner. JoeLog does not appraise firearms or provide insurance."
	allBooksLabel            = "All books"
	staleValueYears          = 3
	maxListedAttachments     = 10

	maxInsuranceReportBytes = 12 << 20
	// Leave room for the rest of the statement when the server allows less.
	packetHeadroom = 1 << 20
)

var (
	ErrReportTooLarge    = errors.New("this report is too large to save; choose one book or leave out photos")
	errPhotosUnavailable = errors.New("photo storage is not available; leave out photos and try again")
)

//go:embed fonts/DejaVuSansCondensed.ttf
var reportFont []byte

//go:embed fonts/DejaVuSansCondensed-Bold.ttf
var reportFontBold []byte

type insuranceReport struct {
	CollectionName    string
	Scope             string
	GeneratedOn       string
	StaleBefore       string
	IncludesLocation  bool
	IncludesPhotos    bool
	Records           []insuranceRecord
	TotalValue        moneyTotal
	TotalPurchase     moneyTotal
	Flagged           int
	PhotosUnavailable int
	PhotoDocumentIDs  []string
}

type insuranceRecord struct {
	ID                 string
	BookName           string
	RecordNumber       int64
	SerialNumber       string
	Manufacturer       string
	Importer           string
	Model              string
	Caliber            string
	FirearmType        string
	AcquisitionDate    string
	PurchasePriceCents *int64
	Value              *inventory.Valuation
	Profile            inventory.Profile
	PossessionStatus   inventory.PossessionStatus
	LocationPath       string
	Custodian          string
	Attachments        []string
	PhotoDocumentID    string
	Photo              *reportPhoto
}

// moneyTotal counts missing amounts so a partial total is never presented as
// complete.
type moneyTotal struct {
	Cents    int64
	Missing  int
	Overflow bool
}

func (total *moneyTotal) add(cents *int64) {
	switch {
	case cents == nil:
		total.Missing++
	case *cents > math.MaxInt64-total.Cents:
		total.Overflow = true
	default:
		total.Cents += *cents
	}
}

func (total moneyTotal) label() string {
	if total.Overflow {
		return "Too large to total"
	}
	return inventory.FormatUSD(total.Cents)
}

// WithPhotos supplies attachment access for reports that include photos.
func (service *Service) WithPhotos(reader PhotoReader) *Service {
	service.photos = reader
	return service
}

// RequestInsuranceReport queues a PDF for one book, or for the whole collection
// when bookID is empty.
func (service *Service) RequestInsuranceReport(ctx context.Context, bookID string, includePhotos, includeLocation bool) (ReportRun, error) {
	return service.requestReport(ctx, insuranceInventoryKind, bookID, "pdf",
		reportOptions{IncludeLocation: includeLocation, IncludePhotos: includePhotos})
}

func (service *Service) generateInsuranceReport(ctx context.Context, run ReportRun, options reportOptions) ([]byte, insuranceReport, error) {
	limit, err := service.insuranceReportLimit(ctx)
	if err != nil {
		return nil, insuranceReport{}, err
	}
	report, err := service.loadInsuranceReport(ctx, run.BookID, options)
	if err != nil {
		return nil, insuranceReport{}, err
	}
	if err := service.loadInsurancePhotos(ctx, &report, limit); err != nil {
		return nil, insuranceReport{}, err
	}
	content, err := encodeInsurancePDF(report)
	if err != nil {
		return nil, insuranceReport{}, err
	}
	if len(content) > limit {
		return nil, insuranceReport{}, ErrReportTooLarge
	}
	return content, report, nil
}

func (service *Service) insuranceReportLimit(ctx context.Context) (int, error) {
	var packet int
	if err := service.store.DB().QueryRowContext(ctx, `SELECT @@max_allowed_packet`).Scan(&packet); err != nil {
		return 0, fmt.Errorf("read database packet limit: %w", err)
	}
	return min(maxInsuranceReportBytes, packet-packetHeadroom), nil
}

func (service *Service) loadInsuranceReport(ctx context.Context, bookID string, options reportOptions) (insuranceReport, error) {
	organizationID := service.store.OrganizationID()
	report := insuranceReport{Scope: allBooksLabel, IncludesLocation: options.IncludeLocation, IncludesPhotos: options.IncludePhotos}
	var timeZone string
	if err := service.store.DB().QueryRowContext(ctx, `
		SELECT display_name, time_zone FROM organizations WHERE id = ?
	`, organizationID).Scan(&report.CollectionName, &timeZone); err != nil {
		return insuranceReport{}, fmt.Errorf("load insurance report heading: %w", err)
	}
	location, err := time.LoadLocation(timeZone)
	if err != nil {
		location = time.UTC
	}
	today := service.now().In(location)
	report.GeneratedOn = today.Format("January 2, 2006")
	report.StaleBefore = today.AddDate(-staleValueYears, 0, 0).Format("2006-01-02")
	if bookID != "" {
		if err := service.store.DB().QueryRowContext(ctx, `
			SELECT display_name FROM bound_books WHERE organization_id = ? AND id = ?
		`, organizationID, bookID).Scan(&report.Scope); err != nil {
			return insuranceReport{}, fmt.Errorf("load insurance report book: %w", err)
		}
	}
	rows, err := service.store.DB().QueryContext(ctx, `
		WITH RECURSIVE location_paths(id, path) AS (
			SELECT id, CAST(name AS CHAR(2000))
			FROM storage_locations
			WHERE organization_id = ? AND parent_id IS NULL
			UNION ALL
			SELECT child.id, CONCAT(parent.path, ' / ', child.name)
			FROM storage_locations child
			JOIN location_paths parent ON parent.id = child.parent_id
			WHERE child.organization_id = ?
		)
		SELECT records.id, books.display_name, records.record_number,
		       versions.serial_number, versions.manufacturer, COALESCE(versions.importer, ''),
		       versions.model, versions.caliber, versions.firearm_type, versions.acquisition_date,
		       versions.purchase_price_cents, possession.status,
		       COALESCE(paths.path, ''), COALESCE(custodian.display_name, '')
		FROM firearm_records records
		JOIN bound_books books
		  ON books.organization_id = records.organization_id AND books.id = records.book_id
		JOIN firearm_record_versions versions
		  ON versions.organization_id = records.organization_id
		 AND versions.firearm_id = records.id
		 AND versions.version = records.current_version
		JOIN firearm_possession_states possession
		  ON possession.organization_id = records.organization_id AND possession.firearm_id = records.id
		LEFT JOIN location_paths paths ON paths.id = possession.current_location_id
		LEFT JOIN contacts custodian
		  ON custodian.organization_id = records.organization_id
		 AND custodian.id = possession.current_custodian_contact_id
		WHERE records.organization_id = ? AND records.status = 'on_hand' AND (? = '' OR records.book_id = ?)
		ORDER BY books.display_name COLLATE utf8mb4_unicode_ci, books.id, records.record_number
	`, organizationID, organizationID, organizationID, bookID, bookID)
	if err != nil {
		return insuranceReport{}, fmt.Errorf("query insurance report: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var record insuranceRecord
		if err := rows.Scan(&record.ID, &record.BookName, &record.RecordNumber, &record.SerialNumber,
			&record.Manufacturer, &record.Importer, &record.Model, &record.Caliber, &record.FirearmType,
			&record.AcquisitionDate, &record.PurchasePriceCents, &record.PossessionStatus,
			&record.LocationPath, &record.Custodian); err != nil {
			return insuranceReport{}, fmt.Errorf("scan insurance report: %w", err)
		}
		if !options.IncludeLocation {
			record.LocationPath, record.Custodian = "", ""
		}
		report.Records = append(report.Records, record)
	}
	if err := rows.Err(); err != nil {
		return insuranceReport{}, fmt.Errorf("iterate insurance report: %w", err)
	}
	return report, service.addInsuranceDetails(ctx, &report)
}

func (service *Service) addInsuranceDetails(ctx context.Context, report *insuranceReport) error {
	organizationID := service.store.OrganizationID()
	ids := make([]string, len(report.Records))
	positions := make(map[string]int, len(report.Records))
	for index, record := range report.Records {
		ids[index] = record.ID
		positions[record.ID] = index
	}
	profiles, err := inventory.CurrentProfiles(ctx, service.store.DB(), organizationID, ids)
	if err != nil {
		return err
	}
	values, err := inventory.CurrentValuations(ctx, service.store.DB(), organizationID, ids)
	if err != nil {
		return err
	}
	for index := range report.Records {
		record := &report.Records[index]
		record.Profile = profiles[record.ID]
		var cents *int64
		if value, exists := values[record.ID]; exists {
			record.Value, cents = &value, value.AmountCents
		}
		report.TotalValue.add(cents)
		report.TotalPurchase.add(record.PurchasePriceCents)
		if incidentLabel(record.PossessionStatus) != "" {
			report.Flagged++
		}
	}
	rows, err := service.store.DB().QueryContext(ctx, `
		SELECT id, firearm_id, original_filename, content_type
		FROM documents
		WHERE organization_id = ? AND deleted_at IS NULL
		ORDER BY created_at DESC, id DESC
	`, organizationID)
	if err != nil {
		return fmt.Errorf("query insurance attachments: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var documentID, firearmID, filename, contentType string
		if err := rows.Scan(&documentID, &firearmID, &filename, &contentType); err != nil {
			return fmt.Errorf("scan insurance attachment: %w", err)
		}
		position, included := positions[firearmID]
		if !included {
			continue
		}
		record := &report.Records[position]
		record.Attachments = append(record.Attachments, filename)
		if record.PhotoDocumentID == "" && strings.HasPrefix(contentType, "image/") {
			record.PhotoDocumentID = documentID
		}
	}
	return rows.Err()
}

func (service *Service) loadInsurancePhotos(ctx context.Context, report *insuranceReport, limit int) error {
	if !report.IncludesPhotos {
		return nil
	}
	if service.photos == nil {
		return errPhotosUnavailable
	}
	total := 0
	for index := range report.Records {
		record := &report.Records[index]
		if record.PhotoDocumentID == "" {
			continue
		}
		photo, err := loadReportPhoto(ctx, service.photos, record.PhotoDocumentID)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			report.PhotosUnavailable++
			continue
		}
		if total += len(photo.content); total > limit {
			return ErrReportTooLarge
		}
		record.Photo = &photo
		report.PhotoDocumentIDs = append(report.PhotoDocumentIDs, record.PhotoDocumentID)
	}
	return nil
}

func incidentLabel(status inventory.PossessionStatus) string {
	switch status {
	case inventory.PossessionStolen:
		return "REPORTED STOLEN"
	case inventory.PossessionLost:
		return "REPORTED LOST"
	case inventory.PossessionDestroyed:
		return "REPORTED DESTROYED"
	default:
		return ""
	}
}

const (
	pdfFont       = "DejaVu"
	pdfMargin     = 15.0
	pdfWidth      = 185.9
	pdfBottom     = 260.0
	pdfLineHeight = 4.6
	photoWidth    = 52.0
	photoHeight   = 39.0
	labelWidth    = 30.0
)

type pdfField struct {
	label string
	lines []string
}

func encodeInsurancePDF(report insuranceReport) ([]byte, error) {
	pdf := gofpdf.New("P", "mm", "Letter", "")
	pdf.SetCreationDate(time.Unix(0, 0).UTC())
	pdf.SetModificationDate(time.Unix(0, 0).UTC())
	pdf.SetTitle("Insurance Inventory - "+report.CollectionName, true)
	pdf.AddUTF8FontFromBytes(pdfFont, "", reportFont)
	pdf.AddUTF8FontFromBytes(pdfFont, "B", reportFontBold)
	pdf.SetMargins(pdfMargin, pdfMargin, pdfMargin)
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetFooterFunc(func() {
		pdf.SetY(-13)
		pdf.SetFont(pdfFont, "", 7)
		pdf.SetTextColor(90, 90, 90)
		pdf.CellFormat(pdfWidth-20, 4, insuranceDisclaimer, "", 0, "L", false, 0, "")
		pdf.CellFormat(20, 4, "Page "+strconv.Itoa(pdf.PageNo()), "", 0, "R", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	})
	pdf.AddPage()
	drawInsuranceSummary(pdf, report)
	if len(report.Records) > 0 {
		pdf.AddPage()
	}
	for index, record := range report.Records {
		drawInsuranceRecord(pdf, report, record, index)
	}
	var buffer bytes.Buffer
	if err := pdf.Output(&buffer); err != nil {
		return nil, fmt.Errorf("render insurance report PDF: %w", err)
	}
	return buffer.Bytes(), nil
}

func drawInsuranceSummary(pdf *gofpdf.Fpdf, report insuranceReport) {
	pdf.SetFont(pdfFont, "B", 20)
	pdf.CellFormat(0, 11, "Firearm insurance inventory", "", 1, "L", false, 0, "")
	pdf.SetFont(pdfFont, "", 12)
	for _, line := range wrapPDFText(pdf, report.CollectionName, pdfWidth) {
		pdf.CellFormat(0, 6, line, "", 1, "L", false, 0, "")
	}
	pdf.Ln(5)
	count := len(report.Records)
	recorded := func(total moneyTotal) string {
		return fmt.Sprintf("%s for %d of %d firearms", total.label(), count-total.Missing, count)
	}
	fields := [][2]string{
		{"Prepared", report.GeneratedOn}, {"Books", report.Scope}, {"Firearms", strconv.Itoa(count)},
		{"Recorded value", recorded(report.TotalValue)}, {"Purchase price", recorded(report.TotalPurchase)},
		{"No value recorded", strconv.Itoa(report.TotalValue.Missing)}, {"No purchase price", strconv.Itoa(report.TotalPurchase.Missing)},
	}
	if report.Flagged > 0 {
		fields = append(fields, [2]string{"Lost, stolen, or destroyed", fmt.Sprintf("%d, included in the totals and marked", report.Flagged)})
	}
	if report.PhotosUnavailable > 0 {
		fields = append(fields, [2]string{"Photos unavailable", strconv.Itoa(report.PhotosUnavailable)})
	}
	for _, field := range fields {
		top := pdf.GetY()
		pdf.SetFont(pdfFont, "B", 10)
		pdf.CellFormat(55, 6, field[0], "", 0, "L", false, 0, "")
		pdf.SetFont(pdfFont, "", 10)
		for _, line := range wrapPDFText(pdf, field[1], pdfWidth-55) {
			pdf.SetXY(pdfMargin+55, top)
			pdf.CellFormat(pdfWidth-55, 6, line, "", 0, "L", false, 0, "")
			top += 6
		}
		pdf.SetXY(pdfMargin, top)
	}
	pdf.Ln(5)
	pdf.SetFont(pdfFont, "", 9)
	explanation := "Totals include only recorded amounts. A missing value is never replaced by the purchase price. " +
		"Firearms with a permanent disposition are not listed. " + insuranceDisclaimer
	for _, line := range wrapPDFText(pdf, explanation, pdfWidth) {
		pdf.CellFormat(0, 5, line, "", 1, "L", false, 0, "")
	}
}

func drawInsuranceRecord(pdf *gofpdf.Fpdf, report insuranceReport, record insuranceRecord, index int) {
	textLeft, textWidth := pdfMargin, pdfWidth
	if report.IncludesPhotos {
		textLeft, textWidth = pdfMargin+photoWidth+5, pdfWidth-photoWidth-5
	}
	pdf.SetFont(pdfFont, "B", 11)
	title := wrapPDFText(pdf, record.Manufacturer+" "+record.Model, textWidth)
	pdf.SetFont(pdfFont, "", 8.5)
	fields := insuranceFields(pdf, report, record, textWidth-labelWidth)
	incident := incidentLabel(record.PossessionStatus)
	height := float64(len(title)) * 5.5
	if incident != "" {
		height += 5.5
	}
	for _, field := range fields {
		height += float64(len(field.lines)) * pdfLineHeight
	}
	if report.IncludesPhotos {
		height = max(height, photoHeight)
	}
	if pdf.GetY()+height > pdfBottom && pdf.GetY() > pdfMargin {
		pdf.AddPage()
	}
	top := pdf.GetY()
	if report.IncludesPhotos {
		drawInsurancePhoto(pdf, record, index, top)
	}
	y := top
	line := func(x, width, lineHeight float64, text string) {
		pdf.SetXY(x, y)
		pdf.CellFormat(width, lineHeight, text, "", 0, "L", false, 0, "")
	}
	pdf.SetFont(pdfFont, "B", 11)
	for _, text := range title {
		line(textLeft, textWidth, 5.5, text)
		y += 5.5
	}
	if incident != "" {
		pdf.SetFont(pdfFont, "B", 9)
		pdf.SetTextColor(170, 0, 0)
		line(textLeft, textWidth, 5.5, incident)
		pdf.SetTextColor(0, 0, 0)
		y += 5.5
	}
	for _, field := range fields {
		pdf.SetFont(pdfFont, "B", 8.5)
		line(textLeft, labelWidth, pdfLineHeight, field.label)
		pdf.SetFont(pdfFont, "", 8.5)
		for _, text := range field.lines {
			// Only an entry taller than a page reaches this point.
			if y+pdfLineHeight > pdfBottom+0.01 {
				pdf.AddPage()
				y, top, height = pdfMargin, pdfMargin, 0
			}
			line(textLeft+labelWidth, textWidth-labelWidth, pdfLineHeight, text)
			y += pdfLineHeight
		}
	}
	bottom := max(top+height, y) + 3
	pdf.SetDrawColor(200, 200, 200)
	pdf.Line(pdfMargin, bottom, pdfMargin+pdfWidth, bottom)
	pdf.SetXY(pdfMargin, bottom+3)
}

func insuranceFields(pdf *gofpdf.Fpdf, report insuranceReport, record insuranceRecord, width float64) []pdfField {
	value := "Not recorded"
	if record.Value != nil {
		value = fmt.Sprintf("%s, %s, %s", inventory.FormatUSD(*record.Value.AmountCents), strings.ToLower(record.Value.Basis.Label()), record.Value.ValuedOn)
		if record.Value.Source != "" {
			value += ", " + record.Value.Source
		}
		if record.Value.ValuedOn < report.StaleBefore {
			value += " (may be out of date)"
		}
	}
	price := "Not recorded"
	if record.PurchasePriceCents != nil {
		price = inventory.FormatUSD(*record.PurchasePriceCents)
	}
	condition := record.Profile.ConditionGrade.Label()
	if condition == "" {
		condition = "Not recorded"
	}
	entries := [][2]string{
		{"Serial number", record.SerialNumber}, {"Type", record.FirearmType + ", " + record.Caliber},
		{"Importer", record.Importer}, {"Acquired", record.AcquisitionDate}, {"Purchase price", price},
		{"Value", value}, {"Condition", condition}, {"Condition notes", record.Profile.ConditionNotes},
	}
	if report.IncludesLocation {
		place := strings.ReplaceAll(string(record.PossessionStatus), "_", " ")
		for _, detail := range []string{record.LocationPath, record.Custodian} {
			if detail != "" {
				place += ", " + detail
			}
		}
		entries = append(entries, [2]string{"Location", place})
	}
	attachments := record.Attachments
	if extra := len(attachments) - maxListedAttachments; extra > 0 {
		attachments = append(append([]string{}, attachments[:maxListedAttachments]...), fmt.Sprintf("and %d more", extra))
	}
	entries = append(entries, [2]string{"Attachments", strings.Join(attachments, ", ")},
		[2]string{"JoeLog record", fmt.Sprintf("%s, number %d", record.BookName, record.RecordNumber)})
	fields := make([]pdfField, 0, len(entries))
	for _, entry := range entries {
		if entry[1] != "" {
			fields = append(fields, pdfField{label: entry[0], lines: wrapPDFText(pdf, entry[1], width)})
		}
	}
	return fields
}

func drawInsurancePhoto(pdf *gofpdf.Fpdf, record insuranceRecord, index int, top float64) {
	if record.Photo == nil {
		label := "No photo"
		if record.PhotoDocumentID != "" {
			label = "Photo unavailable"
		}
		pdf.SetDrawColor(200, 200, 200)
		pdf.Rect(pdfMargin, top, photoWidth, photoHeight, "D")
		pdf.SetFont(pdfFont, "", 8)
		pdf.SetXY(pdfMargin, top+photoHeight/2-2)
		pdf.CellFormat(photoWidth, 4, label, "", 0, "C", false, 0, "")
		return
	}
	scale := min(photoWidth/float64(record.Photo.width), photoHeight/float64(record.Photo.height))
	width, height := float64(record.Photo.width)*scale, float64(record.Photo.height)*scale
	name, options := "photo-"+strconv.Itoa(index), gofpdf.ImageOptions{ImageType: "jpg"}
	pdf.RegisterImageOptionsReader(name, options, bytes.NewReader(record.Photo.content))
	pdf.ImageOptions(name, pdfMargin+(photoWidth-width)/2, top+(photoHeight-height)/2, width, height, false, options, 0, "")
}

// wrapPDFText splits text to fit a width in the current font. It always returns
// at least one line.
func wrapPDFText(pdf *gofpdf.Fpdf, text string, width float64) []string {
	width -= 2 * pdf.GetCellMargin()
	lines := []string{""}
	for _, word := range strings.Fields(printablePDFText(text)) {
		current := len(lines) - 1
		candidate := strings.TrimSpace(lines[current] + " " + word)
		if pdf.GetStringWidth(candidate) <= width {
			lines[current] = candidate
			continue
		}
		if lines[current] != "" {
			lines = append(lines, "")
			current++
		}
		for _, character := range word {
			if lines[current] != "" && pdf.GetStringWidth(lines[current]+string(character)) > width {
				lines = append(lines, "")
				current++
			}
			lines[current] += string(character)
		}
	}
	return lines
}

// printablePDFText replaces characters the PDF library cannot encode.
func printablePDFText(text string) string {
	return strings.Map(func(character rune) rune {
		switch {
		case unicode.IsSpace(character):
			return ' '
		case unicode.IsControl(character), unicode.Is(unicode.Cf, character):
			return -1
		case character > 0xFFFF:
			return '\u25A1'
		default:
			return character
		}
	}, text)
}
