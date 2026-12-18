-- name: InsertUnit :one
INSERT INTO units (business_id, code, name, coretax_unit_code) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: UpdateUnit :one
UPDATE units SET code = $3, name = $4, is_archived = $5, coretax_unit_code = $6 WHERE business_id = $1 AND id = $2 RETURNING *;

-- name: ListUnits :many
SELECT * FROM units WHERE business_id = @business_id
  AND (sqlc.narg('archived')::boolean IS NULL OR is_archived = sqlc.narg('archived'))
ORDER BY code;

-- name: DeleteUnit :execrows
DELETE FROM units WHERE business_id = $1 AND id = $2;

-- name: InsertItemCategory :one
INSERT INTO item_categories (business_id, name) VALUES ($1, $2) RETURNING *;

-- name: UpdateItemCategory :one
UPDATE item_categories SET name = $3, is_archived = $4 WHERE business_id = $1 AND id = $2 RETURNING *;

-- name: ListItemCategories :many
SELECT * FROM item_categories WHERE business_id = @business_id
  AND (sqlc.narg('archived')::boolean IS NULL OR is_archived = sqlc.narg('archived'))
ORDER BY name;

-- name: DeleteItemCategory :execrows
DELETE FROM item_categories WHERE business_id = $1 AND id = $2;

-- name: InsertItem :one
INSERT INTO items (business_id, code, name, description, type, category_id, unit_id, sku, barcode, sell_price, buy_price,
  sales_tax_id, purchase_tax_id, coretax_code, coretax_kind, income_account_id, expense_account_id, inventory_account_id,
  cogs_account_id, costing_method, track_stock, min_stock)
VALUES (@business_id, @code, @name, @description, @type, @category_id, @unit_id, @sku, @barcode, @sell_price, @buy_price,
  @sales_tax_id, @purchase_tax_id, @coretax_code, @coretax_kind, @income_account_id, @expense_account_id, @inventory_account_id,
  @cogs_account_id, @costing_method, @track_stock, @min_stock)
RETURNING *;

-- name: UpdateItem :one
UPDATE items SET code = @code, name = @name, description = @description, type = @type, category_id = @category_id,
  unit_id = @unit_id, sku = @sku, barcode = @barcode, sell_price = @sell_price, buy_price = @buy_price,
  sales_tax_id = @sales_tax_id, purchase_tax_id = @purchase_tax_id, coretax_code = @coretax_code, coretax_kind = @coretax_kind,
  income_account_id = @income_account_id, expense_account_id = @expense_account_id, inventory_account_id = @inventory_account_id,
  cogs_account_id = @cogs_account_id, costing_method = @costing_method, track_stock = @track_stock, min_stock = @min_stock,
  is_archived = @is_archived, updated_at = now()
WHERE business_id = @business_id AND id = @id
RETURNING *;

-- name: GetItem :one
SELECT * FROM items WHERE business_id = $1 AND id = $2;

-- name: ListItems :many
SELECT * FROM items
WHERE business_id = @business_id
  AND (sqlc.narg('type')::text IS NULL OR type = sqlc.narg('type'))
  AND (@include_archived::boolean OR NOT is_archived)
  AND (sqlc.narg('search')::text IS NULL OR name ILIKE '%' || sqlc.narg('search') || '%'
       OR code ILIKE '%' || sqlc.narg('search') || '%' OR sku ILIKE '%' || sqlc.narg('search') || '%'
       OR barcode = sqlc.narg('search'))
ORDER BY lower(name), code
LIMIT @lim OFFSET @off;

-- name: DeleteItem :execrows
DELETE FROM items WHERE business_id = $1 AND id = $2;

-- name: ItemHasMoves :one
SELECT EXISTS (SELECT 1 FROM stock_moves WHERE business_id = $1 AND item_id = $2);

-- name: ListItemUnits :many
SELECT iu.*, u.code AS unit_code, u.name AS unit_name FROM item_units iu JOIN units u ON u.id = iu.unit_id
WHERE iu.item_id = $1 ORDER BY iu.factor;

-- name: DeleteItemUnits :exec
DELETE FROM item_units WHERE item_id = $1;

-- name: InsertItemUnit :exec
INSERT INTO item_units (item_id, business_id, unit_id, factor, sell_price) VALUES ($1, $2, $3, $4, $5);
