package web

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/joewils/joeffl/internal/inventory"
)

type profileForm struct {
	ExpectedVersion int64
	ConditionGrade  inventory.ConditionGrade
	ConditionNotes  string
	Notes           string
}

type valuationForm struct {
	Amount     string
	Basis      inventory.ValuationBasis
	ValuedOn   string
	Source     string
	DocumentID string
	Corrects   string
	Withdraw   bool
}

type valuationView struct {
	inventory.Valuation
	Amount string
}

func newValuationView(valuation inventory.Valuation) valuationView {
	view := valuationView{Valuation: valuation, Amount: "Withdrawn"}
	if valuation.AmountCents != nil {
		view.Amount = inventory.FormatUSD(*valuation.AmountCents)
	}
	return view
}

func (handlers *authHandlers) updateProfile(response http.ResponseWriter, request *http.Request) {
	request.Body = http.MaxBytesReader(response, request.Body, 64<<10)
	if !handlers.csrf.valid(request) {
		http.Error(response, "invalid form token", http.StatusForbidden)
		return
	}
	form := profileForm{
		ConditionGrade: inventory.ConditionGrade(request.PostFormValue("condition_grade")),
		ConditionNotes: request.PostFormValue("condition_notes"), Notes: request.PostFormValue("notes"),
	}
	var err error
	form.ExpectedVersion, err = strconv.ParseInt(request.PostFormValue("expected_version"), 10, 64)
	service, serviceErr := requestInventoryService(request)
	if err != nil {
		err = errors.New("profile version is invalid")
	} else if err = serviceErr; err == nil {
		_, err = service.UpdateProfile(request.Context(), inventory.ProfileInput{
			RecordID: request.PathValue("recordID"), ExpectedVersion: form.ExpectedVersion,
			ConditionGrade: &form.ConditionGrade, ConditionNotes: &form.ConditionNotes, Notes: &form.Notes,
		})
	}
	if err != nil {
		handlers.renderRecord(response, request, inventoryErrorStatus(err), detailErrorMessage(err), func(data *recordPageData) {
			data.ProfileForm = form
		})
		return
	}
	http.Redirect(response, request, "/app/inventory/"+request.PathValue("recordID")+"#condition-value", http.StatusSeeOther)
}

func (handlers *authHandlers) recordValuation(response http.ResponseWriter, request *http.Request) {
	request.Body = http.MaxBytesReader(response, request.Body, 16<<10)
	if !handlers.csrf.valid(request) {
		http.Error(response, "invalid form token", http.StatusForbidden)
		return
	}
	form := valuationForm{
		Amount: request.PostFormValue("amount"), Basis: inventory.ValuationBasis(request.PostFormValue("basis")),
		ValuedOn: request.PostFormValue("valued_on"), Source: request.PostFormValue("source"),
		DocumentID: request.PostFormValue("document_id"), Corrects: request.PostFormValue("corrects_valuation_id"),
		Withdraw: request.PostFormValue("withdraw") == "true",
	}
	input := inventory.ValuationInput{RecordID: request.PathValue("recordID"), CorrectsValuationID: form.Corrects, Withdraw: form.Withdraw}
	service, err := requestInventoryService(request)
	if err == nil && !form.Withdraw {
		input.Basis, input.ValuedOn, input.Source, input.DocumentID = form.Basis, form.ValuedOn, form.Source, form.DocumentID
		input.AmountCents, err = parseOptionalMoney(form.Amount)
	}
	if err == nil {
		_, err = service.RecordValuation(request.Context(), input)
	}
	if err != nil {
		handlers.renderRecord(response, request, inventoryErrorStatus(err), detailErrorMessage(err), func(data *recordPageData) {
			data.ValuationForm = form
		})
		return
	}
	http.Redirect(response, request, "/app/inventory/"+request.PathValue("recordID")+"#condition-value", http.StatusSeeOther)
}

func detailErrorMessage(err error) string {
	if errors.Is(err, inventory.ErrInventoryConflict) {
		return "Someone else changed this record. Your entries are still in the form. Copy anything you need, then reload the page before saving."
	}
	return err.Error()
}
