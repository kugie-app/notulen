-- +goose Up
-- DJP unit-of-measure code (coretax.Units, "UM.0021" = Piece) for the
-- Coretax e-Faktur XML. Nullable: a unit without one is reported by the VAT
-- worksheet as a validation issue.
ALTER TABLE units ADD COLUMN coretax_unit_code text CHECK (coretax_unit_code IS NULL OR coretax_unit_code ~ '^UM\.[0-9]{4}$');

UPDATE units SET coretax_unit_code = m.code
  FROM (VALUES ('PCS','UM.0021'), ('UNIT','UM.0018'), ('BOX','UM.0022'), ('PAK','UM.0033'), ('LUSIN','UM.0017'),
               ('KG','UM.0003'), ('GR','UM.0004'), ('LTR','UM.0007'), ('M','UM.0013'), ('JAM','UM.0027'), ('BLN','UM.0024'))
       AS m(unit, code)
 WHERE units.code = m.unit AND units.coretax_unit_code IS NULL;

-- +goose Down
ALTER TABLE units DROP COLUMN coretax_unit_code;
