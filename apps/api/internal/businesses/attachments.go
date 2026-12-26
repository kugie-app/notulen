package businesses

import (
	"net/http"

	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// attachmentModules maps what a file is attached to onto the module whose
// permissions guard it. Uploads for anything else are refused, so a new kind
// of attachment has to be added here first.
var attachmentModules = map[string]tenancy.Module{
	"sales_invoice":         tenancy.ModSales,
	"purchase_bill":         tenancy.ModPurchases,
	"expense":               tenancy.ModExpenses,
	"bank_statement_import": tenancy.ModBank,
	"reimbursement":         tenancy.ModReimbursements, // plus app.GuardFiles: own requests only
	"purchase_request":      tenancy.ModReimbursements, // the same
}

// attachmentModule returns the module guarding files on entity. Files on an
// unknown entity fall back to settings, which staff and viewers don't have.
func attachmentModule(entity string) tenancy.Module {
	if m, ok := attachmentModules[entity]; ok {
		return m
	}
	return tenancy.ModSettings
}

// checkAttach allows a file to be added by anyone who can create or edit the
// document: a new document is saved first and its files follow.
func checkAttach(b tenancy.Business, entity string) error {
	m, ok := attachmentModules[entity]
	if !ok {
		return httpjson.Invalid(map[string]string{"entity": "invalid"})
	}
	if !b.Can(m, tenancy.Create) && !b.Can(m, tenancy.Edit) {
		return httpjson.ErrForbidden
	}
	return nil
}

// checkDetach allows a file to be removed by anyone who can edit the document,
// and lets the uploader take back a file that is not on a document yet.
func checkDetach(b tenancy.Business, att sqlc.Attachment) error {
	m := attachmentModule(att.Entity)
	own := att.EntityID == nil && att.UploadedBy != nil && *att.UploadedBy == b.UserID
	if b.Can(m, tenancy.Edit) || (own && b.Can(m, tenancy.Create)) {
		return nil
	}
	return httpjson.ErrForbidden
}

// requireAttachmentView rejects callers who can't view the module of ?entity=.
func requireAttachmentView(r *http.Request) error {
	return tenancy.Check(r.Context(), attachmentModule(r.URL.Query().Get("entity")), tenancy.View)
}
