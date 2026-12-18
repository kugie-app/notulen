-- name: InsertWarehouse :one
INSERT INTO warehouses (business_id, code, name, address, is_default) VALUES ($1, $2, $3, $4, $5) RETURNING *;

-- name: UpdateWarehouse :one
UPDATE warehouses SET code = $3, name = $4, address = $5, is_archived = $6, updated_at = now()
WHERE business_id = $1 AND id = $2 RETURNING *;

-- name: GetWarehouse :one
SELECT * FROM warehouses WHERE business_id = $1 AND id = $2;

-- name: ListWarehouses :many
SELECT * FROM warehouses WHERE business_id = @business_id
  AND (sqlc.narg('archived')::boolean IS NULL OR is_archived = sqlc.narg('archived'))
ORDER BY is_default DESC, code;

-- name: DeleteWarehouse :execrows
DELETE FROM warehouses WHERE business_id = $1 AND id = $2 AND NOT is_default;

-- name: GetInventorySettings :one
SELECT allow_negative_stock FROM inventory_settings WHERE business_id = $1;

-- name: UpsertInventorySettings :exec
INSERT INTO inventory_settings (business_id, allow_negative_stock) VALUES ($1, $2)
ON CONFLICT (business_id) DO UPDATE SET allow_negative_stock = EXCLUDED.allow_negative_stock;
