-- name: InsertAssetCategory :one
INSERT INTO asset_categories (business_id, name, asset_account_id, accumulated_account_id, expense_account_id,
  method, useful_life_months, fiscal_group, fiscal_method)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: UpdateAssetCategory :one
UPDATE asset_categories SET name = $3, asset_account_id = $4, accumulated_account_id = $5, expense_account_id = $6,
  method = $7, useful_life_months = $8, fiscal_group = $9, fiscal_method = $10, is_archived = $11, updated_at = now()
WHERE business_id = $1 AND id = $2
RETURNING *;

-- name: GetAssetCategory :one
SELECT * FROM asset_categories WHERE business_id = $1 AND id = $2;

-- name: ListAssetCategories :many
SELECT * FROM asset_categories WHERE business_id = $1 ORDER BY name;

-- name: AssetCategoryInUse :one
SELECT EXISTS (SELECT 1 FROM fixed_assets WHERE business_id = $1 AND category_id = $2);

-- name: DeleteAssetCategory :execrows
DELETE FROM asset_categories WHERE business_id = $1 AND id = $2;

-- name: InsertFixedAsset :one
INSERT INTO fixed_assets (business_id, number, name, category_id, acquisition_date, cost, residual_value, quantity,
  location, contact_id, description, depreciation_start, asset_account_id, accumulated_account_id, expense_account_id,
  method, useful_life_months, switch_to_straight_line, fiscal_group, fiscal_method, acquisition_mode, credit_account_id,
  opening_as_of, opening_accumulated, opening_fiscal_accumulated)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25)
RETURNING *;

-- name: UpdateFixedAsset :one
UPDATE fixed_assets SET name = $3, category_id = $4, acquisition_date = $5, cost = $6, residual_value = $7, quantity = $8,
  location = $9, contact_id = $10, description = $11, depreciation_start = $12, asset_account_id = $13,
  accumulated_account_id = $14, expense_account_id = $15, method = $16, useful_life_months = $17,
  switch_to_straight_line = $18, fiscal_group = $19, fiscal_method = $20, acquisition_mode = $21, credit_account_id = $22,
  opening_as_of = $23, opening_accumulated = $24, opening_fiscal_accumulated = $25, updated_at = now()
WHERE business_id = $1 AND id = $2
RETURNING *;

-- name: GetFixedAsset :one
SELECT * FROM fixed_assets WHERE business_id = $1 AND id = $2;

-- name: GetFixedAssetForUpdate :one
SELECT * FROM fixed_assets WHERE business_id = $1 AND id = $2 FOR UPDATE;

-- name: ListFixedAssets :many
SELECT * FROM fixed_assets
WHERE business_id = $1
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
  AND (sqlc.narg('category_id')::uuid IS NULL OR category_id = sqlc.narg('category_id'))
ORDER BY acquisition_date, number;

-- name: ListDepreciableAssetsForUpdate :many
SELECT * FROM fixed_assets
WHERE business_id = $1 AND status = 'active' AND method <> 'none'
ORDER BY number
FOR UPDATE;

-- name: SetFixedAssetStatus :exec
UPDATE fixed_assets SET status = $3, updated_at = now() WHERE business_id = $1 AND id = $2;

-- name: SetFixedAssetDisposal :one
UPDATE fixed_assets SET status = 'disposed', disposal_date = $3, disposal_type = $4, disposal_proceeds = $5,
  disposal_account_id = $6, disposal_contact_id = $7, disposal_gain_loss = $8, updated_at = now()
WHERE business_id = $1 AND id = $2
RETURNING *;

-- name: ClearFixedAssetDisposal :exec
UPDATE fixed_assets SET status = $3, disposal_date = NULL, disposal_type = NULL, disposal_proceeds = 0,
  disposal_account_id = NULL, disposal_contact_id = NULL, disposal_gain_loss = 0, updated_at = now()
WHERE business_id = $1 AND id = $2;

-- name: DeleteFixedAsset :execrows
DELETE FROM fixed_assets WHERE business_id = $1 AND id = $2;

-- name: InsertAssetDepreciation :exec
INSERT INTO asset_depreciations (business_id, asset_id, period, amount, entry_id)
VALUES ($1, $2, $3, $4, $5);

-- name: ListLiveDepreciations :many
SELECT * FROM asset_depreciations
WHERE business_id = $1 AND asset_id = $2 AND reversed_at IS NULL
ORDER BY period;

-- name: MarkDepreciationReversed :exec
UPDATE asset_depreciations SET reversed_at = now() WHERE business_id = $1 AND id = $2;

-- name: CountLiveDepreciations :one
SELECT count(*) FROM asset_depreciations WHERE business_id = $1 AND asset_id = $2 AND reversed_at IS NULL;
