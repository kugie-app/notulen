-- name: InsertContact :one
INSERT INTO contacts (business_id, code, name, company, is_customer, is_supplier, is_employee, is_foreign, emails, phones,
  billing_address, billing_city, billing_postal_code, shipping_address, shipping_city, shipping_postal_code,
  tax_id_type, tax_id_number, taxpayer_name, nitku, nppkp, is_pkp, country_code, tax_address_same, tax_address,
  prices_include_tax, sales_transaction_type, sales_transaction_code, purchase_transaction_type, purchase_transaction_code,
  payment_terms_days, credit_limit, ar_account_id, ap_account_id, notes, requires_invoice_number)
VALUES (@business_id, @code, @name, @company, @is_customer, @is_supplier, @is_employee, @is_foreign, @emails, @phones,
  @billing_address, @billing_city, @billing_postal_code, @shipping_address, @shipping_city, @shipping_postal_code,
  @tax_id_type, @tax_id_number, @taxpayer_name, @nitku, @nppkp, @is_pkp, @country_code, @tax_address_same, @tax_address,
  @prices_include_tax, @sales_transaction_type, @sales_transaction_code, @purchase_transaction_type, @purchase_transaction_code,
  @payment_terms_days, @credit_limit, @ar_account_id, @ap_account_id, @notes, @requires_invoice_number)
RETURNING *;

-- name: UpdateContact :one
UPDATE contacts SET code = @code, name = @name, company = @company, is_customer = @is_customer, is_supplier = @is_supplier,
  is_employee = @is_employee, is_foreign = @is_foreign, emails = @emails, phones = @phones,
  billing_address = @billing_address, billing_city = @billing_city, billing_postal_code = @billing_postal_code,
  shipping_address = @shipping_address, shipping_city = @shipping_city, shipping_postal_code = @shipping_postal_code,
  tax_id_type = @tax_id_type, tax_id_number = @tax_id_number, taxpayer_name = @taxpayer_name, nitku = @nitku, nppkp = @nppkp,
  is_pkp = @is_pkp, country_code = @country_code, tax_address_same = @tax_address_same, tax_address = @tax_address,
  prices_include_tax = @prices_include_tax, sales_transaction_type = @sales_transaction_type,
  sales_transaction_code = @sales_transaction_code, purchase_transaction_type = @purchase_transaction_type,
  purchase_transaction_code = @purchase_transaction_code, payment_terms_days = @payment_terms_days,
  credit_limit = @credit_limit, ar_account_id = @ar_account_id, ap_account_id = @ap_account_id, notes = @notes,
  is_archived = @is_archived, requires_invoice_number = @requires_invoice_number, updated_at = now()
WHERE business_id = @business_id AND id = @id
RETURNING *;

-- name: GetContact :one
SELECT * FROM contacts WHERE business_id = $1 AND id = $2;

-- name: ListContacts :many
SELECT * FROM contacts
WHERE business_id = @business_id
  AND (sqlc.narg('kind')::text IS NULL
       OR (sqlc.narg('kind') = 'customer' AND is_customer)
       OR (sqlc.narg('kind') = 'supplier' AND is_supplier)
       OR (sqlc.narg('kind') = 'employee' AND is_employee))
  AND (@include_archived::boolean OR NOT is_archived)
  AND (sqlc.narg('search')::text IS NULL
       OR name ILIKE '%' || sqlc.narg('search') || '%'
       OR company ILIKE '%' || sqlc.narg('search') || '%'
       OR code ILIKE '%' || sqlc.narg('search') || '%'
       OR tax_id_number ILIKE '%' || sqlc.narg('search') || '%'
       OR array_to_string(emails, ' ') ILIKE '%' || sqlc.narg('search') || '%')
ORDER BY lower(name), code
LIMIT @lim OFFSET @off;

-- name: ContactHasLines :one
SELECT EXISTS (SELECT 1 FROM journal_lines WHERE business_id = $1 AND contact_id = $2);

-- name: DeleteContact :execrows
DELETE FROM contacts WHERE business_id = $1 AND id = $2;

-- name: ContactCodeExists :one
SELECT EXISTS (SELECT 1 FROM contacts WHERE business_id = $1 AND code = $2);
