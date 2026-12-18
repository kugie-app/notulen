-- +goose Up
-- Report queries filter entries by (business_id, date) and then aggregate
-- their lines. These covering indexes let Postgres answer balance and
-- trial balance aggregates with index-only scans: entry ids by date, then
-- line amounts by entry.
CREATE INDEX journal_entries_business_date_cover_idx ON journal_entries (business_id, date) INCLUDE (id, source_type);
CREATE INDEX journal_lines_entry_cover_idx ON journal_lines (entry_id) INCLUDE (account_id, debit, credit);

-- +goose Down
DROP INDEX journal_lines_entry_cover_idx;
DROP INDEX journal_entries_business_date_cover_idx;
