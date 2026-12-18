package expenses

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/shapes"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	app.Register(app.Module{Name: "expenses", Mount: Mount})
	app.SyncTable("expenses")
	shapes.TableModule["expenses"] = tenancy.ModExpenses
	app.RegisterActionSource("expenses_overdue", overdueSource)
}

type handlers struct{ d *app.Deps }

// Mount adds /expenses, /expense-payments, /expense-withholdings and
// /recurring-expenses.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModExpenses, tenancy.View)
	create := tenancy.Require(tenancy.ModExpenses, tenancy.Create)
	edit := tenancy.Require(tenancy.ModExpenses, tenancy.Edit)
	del := tenancy.Require(tenancy.ModExpenses, tenancy.Delete)

	r.With(view).Method("GET", "/expenses", httpjson.Handler(h.list))
	r.With(view).Method("GET", "/expenses/report", httpjson.Handler(h.report))
	r.With(create).Method("POST", "/expenses", httpjson.Handler(h.create))
	r.With(view).Method("GET", "/expenses/{id}", httpjson.Handler(h.get))
	r.With(edit).Method("PUT", "/expenses/{id}", httpjson.Handler(h.update))
	r.With(del).Method("POST", "/expenses/{id}/void", httpjson.Handler(h.void))
	r.With(create).Method("POST", "/expenses/{id}/payments", httpjson.Handler(h.pay))
	r.With(del).Method("POST", "/expense-payments/{id}/void", httpjson.Handler(h.voidPayment))
	r.With(edit).Method("PUT", "/expense-withholdings/{id}/slip", httpjson.Handler(h.setSlip))

	r.With(view).Method("GET", "/recurring-expenses", httpjson.Handler(h.listRecurring))
	r.With(create).Method("POST", "/recurring-expenses", httpjson.Handler(h.createRecurring))
	r.With(edit).Method("PUT", "/recurring-expenses/{id}", httpjson.Handler(h.updateRecurring))
	r.With(del).Method("DELETE", "/recurring-expenses/{id}", httpjson.Handler(h.deleteRecurring))
	r.With(create).Method("POST", "/recurring-expenses/{id}/run", httpjson.Handler(h.runRecurring))
}

func idParam(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, httpjson.ErrNotFound
	}
	return id, nil
}

func dateParam(r *http.Request, key string) (*time.Time, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(datex.Layout, v)
	if err != nil {
		return nil, httpjson.Invalid(map[string]string{key: "invalid_date"})
	}
	return &t, nil
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	f := ListFilter{Status: q.Get("status"), Query: q.Get("q")}
	var err error
	if f.From, err = dateParam(r, "from"); err != nil {
		return err
	}
	if f.To, err = dateParam(r, "to"); err != nil {
		return err
	}
	if v, err := uuid.Parse(q.Get("contact_id")); err == nil {
		f.ContactID = &v
	}
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	f.Offset, _ = strconv.Atoi(q.Get("offset"))
	rows, err := List(r.Context(), h.d.Pool, f)
	if err != nil {
		return err
	}
	httpjson.OK(w, rows)
	return nil
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	v, err := Get(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, v)
	return nil
}

func (h *handlers) save(w http.ResponseWriter, r *http.Request, id *uuid.UUID) error {
	var in Input
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	var v View
	err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		v, err = Save(r.Context(), tx, id, in)
		return err
	})
	if err != nil {
		return err
	}
	if id == nil {
		httpjson.Created(w, v)
	} else {
		httpjson.OK(w, v)
	}
	return nil
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) error { return h.save(w, r, nil) }

func (h *handlers) update(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	return h.save(w, r, &id)
}

func (h *handlers) void(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error { return Void(r.Context(), tx, id) })
	if err != nil {
		return err
	}
	v, err := Get(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, v)
	return nil
}

func (h *handlers) pay(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var in PaymentInput
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		_, err := Pay(r.Context(), tx, id, in)
		return err
	})
	if err != nil {
		return err
	}
	v, err := Get(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.Created(w, v)
	return nil
}

func (h *handlers) voidPayment(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error { return VoidPayment(r.Context(), tx, id) }); err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"id": id, "voided": true})
	return nil
}

func (h *handlers) setSlip(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var in struct {
		SlipNumber string     `json:"slip_number"`
		SlipDate   datex.Date `json:"slip_date"`
	}
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	var out any
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		v, err := SetSlip(r.Context(), tx, id, in.SlipNumber, in.SlipDate)
		out = v
		return err
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}
