-- name: InsertTax :one
INSERT INTO taxes (business_id, code, name, kind, rate, is_withholding, other_base_num, other_base_den,
  sales_account_key, sales_account_id, purchase_account_key, purchase_account_id, pph_object_code, pph_object_name,
  effective_from, effective_to, description)
VALUES (@business_id, @code, @name, @kind, @rate, @is_withholding, @other_base_num, @other_base_den,
  @sales_account_key, @sales_account_id, @purchase_account_key, @purchase_account_id, @pph_object_code, @pph_object_name,
  @effective_from, @effective_to, @description)
RETURNING *;

-- name: UpdateTax :one
UPDATE taxes SET code = @code, name = @name, kind = @kind, rate = @rate, is_withholding = @is_withholding,
  other_base_num = @other_base_num, other_base_den = @other_base_den, sales_account_key = @sales_account_key,
  sales_account_id = @sales_account_id, purchase_account_key = @purchase_account_key, purchase_account_id = @purchase_account_id,
  pph_object_code = @pph_object_code, pph_object_name = @pph_object_name, effective_from = @effective_from,
  effective_to = @effective_to, description = @description, is_archived = @is_archived, updated_at = now()
WHERE business_id = @business_id AND id = @id
RETURNING *;

-- name: GetTax :one
SELECT * FROM taxes WHERE business_id = $1 AND id = $2;

-- name: ListTaxes :many
SELECT * FROM taxes WHERE business_id = $1 AND (@include_archived::boolean OR NOT is_archived)
ORDER BY kind, rate DESC, code;

-- name: GetTaxesByIDs :many
SELECT * FROM taxes WHERE business_id = $1 AND id = ANY(@ids::uuid[]);

-- name: DeleteTax :execrows
DELETE FROM taxes WHERE business_id = $1 AND id = $2;

-- name: InsertTaxGroup :one
INSERT INTO tax_groups (business_id, code, name, tax_ids) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: UpdateTaxGroup :one
UPDATE tax_groups SET code = $3, name = $4, tax_ids = $5, is_archived = $6, updated_at = now()
WHERE business_id = $1 AND id = $2 RETURNING *;

-- name: GetTaxGroup :one
SELECT * FROM tax_groups WHERE business_id = $1 AND id = $2;

-- name: ListTaxGroups :many
SELECT * FROM tax_groups WHERE business_id = $1 AND (@include_archived::boolean OR NOT is_archived) ORDER BY code;

-- name: DeleteTaxGroup :execrows
DELETE FROM tax_groups WHERE business_id = $1 AND id = $2;
