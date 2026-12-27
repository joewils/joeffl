package web

import (
	"bytes"
	"image"
	"image/jpeg"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

var valuationOptionPattern = regexp.MustCompile(`<option value="([0-9a-f-]{36})">\$1,234\.50, 2026-08-01</option>`)

func TestConditionValueAndNotesBrowserFlow(t *testing.T) {
	fixture := newMilestoneThreeBrowserFixture(t)
	cookies := []*http.Cookie{fixture.session, fixture.csrf}
	recordPath := "/app/inventory/" + fixture.recordIDs[0]
	page := performRequest(t, fixture.server, http.MethodGet, recordPath, nil, cookies)
	if page.Code != http.StatusOK || strings.Count(page.Body.String(), "Not recorded</p>") < 3 {
		t.Fatalf("expected empty condition, value, and price, status=%d", page.Code)
	}
	token := formToken(t, page)

	if denied := performRequest(t, fixture.server, http.MethodPost, recordPath+"/profile", url.Values{"notes": {"x"}}, []*http.Cookie{fixture.session}); denied.Code != http.StatusForbidden {
		t.Fatalf("profile without CSRF status=%d", denied.Code)
	}
	if denied := performRequest(t, fixture.server, http.MethodPost, recordPath+"/valuations", url.Values{"amount": {"1"}}, []*http.Cookie{fixture.session}); denied.Code != http.StatusForbidden {
		t.Fatalf("valuation without CSRF status=%d", denied.Code)
	}
	profile := url.Values{
		"csrf_token": {token}, "expected_version": {"0"}, "condition_grade": {"very_good"},
		"condition_notes": {"Holster wear"}, "notes": {"<script>alert(1)</script>"},
	}
	if saved := performRequest(t, fixture.server, http.MethodPost, recordPath+"/profile", profile, cookies); saved.Code != http.StatusSeeOther {
		t.Fatalf("save profile status=%d body=%q", saved.Code, saved.Body.String())
	}
	profile.Set("notes", "Unsaved text from a stale tab")
	stale := performRequest(t, fixture.server, http.MethodPost, recordPath+"/profile", profile, cookies)
	if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "Unsaved text from a stale tab") || !strings.Contains(stale.Body.String(), "reload the page") {
		t.Fatalf("stale profile should keep the user's text, status=%d", stale.Code)
	}

	value := url.Values{"csrf_token": {token}, "amount": {"1234.50"}, "basis": {"professional_appraisal"}, "valued_on": {"2026-08-01"}}
	rejected := performRequest(t, fixture.server, http.MethodPost, recordPath+"/valuations", value, cookies)
	if rejected.Code != http.StatusUnprocessableEntity || !strings.Contains(rejected.Body.String(), `value="1234.50"`) {
		t.Fatalf("appraisal without a source status=%d", rejected.Code)
	}
	value.Set("source", "Smith Appraisals")
	if saved := performRequest(t, fixture.server, http.MethodPost, recordPath+"/valuations", value, cookies); saved.Code != http.StatusSeeOther {
		t.Fatalf("save value status=%d body=%q", saved.Code, saved.Body.String())
	}
	body := performRequest(t, fixture.server, http.MethodGet, recordPath, nil, cookies).Body.String()
	for _, want := range []string{"$1,234.50", "Professional appraisal", "Smith Appraisals", "Very good", "Holster wear", "&lt;script&gt;"} {
		if !strings.Contains(body, want) {
			t.Errorf("record page is missing %q", want)
		}
	}
	if strings.Contains(body, "<script>alert(1)") {
		t.Error("notes were not escaped")
	}

	missing := performRequest(t, fixture.server, http.MethodGet, "/app/inventory?value=missing", nil, cookies).Body.String()
	if strings.Contains(missing, "SN-M3-001") || !strings.Contains(missing, "SN-M3-002") {
		t.Error("the no-value filter returned the wrong records")
	}
	option := valuationOptionPattern.FindStringSubmatch(body)
	if len(option) != 2 {
		t.Fatal("recorded value is not available to correct")
	}
	withdrawn := performRequest(t, fixture.server, http.MethodPost, recordPath+"/valuations", url.Values{
		"csrf_token": {token}, "corrects_valuation_id": {option[1]}, "withdraw": {"true"}, "basis": {"owner_estimate"}, "valued_on": {"2026-08-02"},
	}, cookies)
	if withdrawn.Code != http.StatusSeeOther {
		t.Fatalf("withdraw value status=%d body=%q", withdrawn.Code, withdrawn.Body.String())
	}
	missing = performRequest(t, fixture.server, http.MethodGet, "/app/inventory?value=missing", nil, cookies).Body.String()
	if !strings.Contains(missing, "SN-M3-001") {
		t.Error("withdrawn value still counts as recorded")
	}
}

func TestInsuranceReportBrowserFlow(t *testing.T) {
	fixture := newMilestoneThreeBrowserFixture(t)
	cookies := []*http.Cookie{fixture.session, fixture.csrf}
	recordPath := "/app/inventory/" + fixture.recordIDs[0]
	record := performRequest(t, fixture.server, http.MethodGet, recordPath, nil, cookies)
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 40, 30)), nil); err != nil {
		t.Fatal(err)
	}
	if uploaded := performMultipartUpload(t, fixture.server, recordPath+"/documents", formToken(t, record), "photo.jpg", "image/jpeg", photo.Bytes(), cookies); uploaded.Code != http.StatusSeeOther {
		t.Fatalf("upload photo status=%d body=%q", uploaded.Code, uploaded.Body.String())
	}
	page := performRequest(t, fixture.server, http.MethodGet, "/app/reports", nil, cookies)
	created := performRequest(t, fixture.server, http.MethodPost, "/app/reports", url.Values{
		"csrf_token": {formToken(t, page)}, "report_kind": {"insurance_inventory"}, "book_id": {""}, "include_photos": {"true"},
	}, cookies)
	if created.Code != http.StatusSeeOther {
		t.Fatalf("create report status=%d body=%q", created.Code, created.Body.String())
	}
	body := performRequest(t, fixture.server, http.MethodGet, "/app/reports", nil, cookies).Body.String()
	match := reportDownloadPattern.FindStringSubmatch(body)
	if len(match) != 2 || !strings.Contains(body, "All books") {
		t.Fatal("generated insurance report is not listed")
	}
	download := performRequest(t, fixture.server, http.MethodGet, match[0], nil, cookies)
	if download.Code != http.StatusOK || !strings.HasPrefix(download.Body.String(), "%PDF") || !strings.Contains(download.Body.String(), "/DCTDecode") {
		t.Fatalf("expected a PDF with the photo, status=%d", download.Code)
	}
}
