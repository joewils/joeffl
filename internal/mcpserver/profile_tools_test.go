package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/joewils/joeffl/internal/platform/database/dbtest"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSDKValueConditionAndInsuranceTools(t *testing.T) {
	f := newArtifactFixture(t)
	ctx := context.Background()
	dbtest.SetOrganizationPlan(t, f.manager.Control(), f.orgID, "collector_plus")
	handler, err := New(f.api.dependencies)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	connect := func(scopes ...string) func(name string, args any, wantCode string) string {
		grant, err := f.api.dependencies.OAuth.CreateGrant(ctx, f.info.UserID, scopes, []string{f.orgID})
		if err != nil {
			t.Fatal(err)
		}
		token := issueCollectionTestToken(t, f.api.dependencies.OAuth, grant, "http://127.0.0.1:8765/callback")
		client := mcp.NewClient(&mcp.Implementation{Name: "values-test", Version: "1.0.0"}, nil)
		session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint: server.URL + "/mcp", HTTPClient: &http.Client{Transport: mcpTestTransport{token: token}},
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })
		return func(name string, args any, wantCode string) string {
			t.Helper()
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			raw, err := json.Marshal(result.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}
			var envelope toolEnvelope
			if err := json.Unmarshal(raw, &envelope); err != nil {
				t.Fatal(err)
			}
			code := ""
			if envelope.Error != nil {
				code = envelope.Error.Code
			}
			if code != wantCode {
				t.Fatalf("%s: code=%q, want %q: %s", name, code, wantCode, raw)
			}
			return string(raw)
		}
	}
	call := connect("inventory:read", "inventory:write", "history:read", "reports:read", "reports:write", "documents:read")
	mutation := func(key string, input map[string]any) map[string]any {
		return map[string]any{"organization_id": f.orgID, "idempotency_key": key, "input": input}
	}
	record := map[string]any{"organization_id": f.orgID, "record_id": f.firearmID}
	history := map[string]any{"organization_id": f.orgID, "record_id": f.firearmID}

	call("inventory_profile_update", mutation("profile-1", map[string]any{
		"record_id": f.firearmID, "expected_version": 0, "condition_grade": "good", "notes": "PRIVATE-NOTE",
	}), "")
	call("inventory_profile_update", mutation("profile-stale", map[string]any{
		"record_id": f.firearmID, "expected_version": 0, "condition_grade": "fair",
	}), "stale_version")
	call("inventory_profile_update", mutation("profile-2", map[string]any{
		"record_id": f.firearmID, "expected_version": 1, "condition_grade": "fair",
	}), "")
	value := mutation("value-1", map[string]any{
		"record_id": f.firearmID, "amount_cents": 7654321, "basis": "owner_estimate", "valued_on": "2026-10-02",
	})
	call("inventory_valuation_record", value, "")
	call("inventory_valuation_record", value, "")

	owner := call("inventory_record", record, "")
	for _, want := range []string{`"purchase_price_cents":4242`, "PRIVATE-NOTE", "7654321", `"condition_grade":"fair"`, `"profile_version":2`} {
		if !strings.Contains(owner, want) {
			t.Errorf("owner record is missing %s: %s", want, owner)
		}
	}
	search := call("inventory_search", map[string]any{"organization_id": f.orgID}, "")
	if strings.Contains(search, "PRIVATE-NOTE") || !strings.Contains(search, "7654321") {
		t.Errorf("search should include value but not notes: %s", search)
	}
	if values := call("inventory_valuation_history", history, ""); strings.Count(values, "7654321") != 1 {
		t.Errorf("a retried value was recorded twice: %s", values)
	}
	var stored int
	if err := f.manager.Control().QueryRow(`
		SELECT COUNT(*) FROM mcp_mutation_receipts WHERE result_json LIKE '%PRIVATE-NOTE%' OR result_json LIKE '%7654321%'
	`).Scan(&stored); err != nil || stored != 0 {
		t.Errorf("retry receipts kept private details: count=%d error=%v", stored, err)
	}

	insurance := map[string]any{"kind": "insurance_inventory", "include_photos": true}
	var queued struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(call("report_request", mutation("insurance-1", insurance), "")), &queued); err != nil {
		t.Fatal(err)
	}
	if generated := call("report_generate", map[string]any{"organization_id": f.orgID, "report_id": queued.Data.ID}, ""); !strings.Contains(generated, `"status":"completed"`) {
		t.Errorf("insurance report: %s", generated)
	}
	connect("reports:write")("report_request", mutation("insurance-no-documents", insurance), "forbidden")

	documentsInput := map[string]any{"organization_id": f.orgID, "firearm_id": f.firearmID}
	call("documents_list", documentsInput, "")
	if _, err := f.manager.Control().Exec(`UPDATE memberships SET role = 'guest' WHERE organization_id = ? AND user_id = ?`, f.orgID, f.info.UserID); err != nil {
		t.Fatal(err)
	}
	// With no owner left, this creates one so the guest's access stays active.
	dbtest.SetOrganizationPlan(t, f.manager.Control(), f.orgID, "collector_plus")
	for _, tool := range []string{"inventory_record", "inventory_history"} {
		guest := call(tool, record, "")
		for _, private := range []string{"PRIVATE-NOTE", "7654321", "price_cents", "current_value"} {
			if strings.Contains(guest, private) {
				t.Errorf("guest %s disclosed %s: %s", tool, private, guest)
			}
		}
	}
	call("documents_list", documentsInput, "document_unavailable")
	call("inventory_valuation_history", history, "forbidden")
	call("inventory_valuation_record", mutation("guest-value", map[string]any{
		"record_id": f.firearmID, "amount_cents": 1, "basis": "owner_estimate", "valued_on": "2026-10-02",
	}), "forbidden")
}
