# Contributing to Notulen

Thanks for helping. Bug reports, fixes, translations and bank statement layouts are all useful.

## Before you start

- Open an issue first for anything larger than a small fix, so we can agree on the approach.
- Report security problems privately: see [SECURITY.md](SECURITY.md).
- Never put real business data in an issue, test or pull request: no real names, tax numbers, account numbers or bank statements. Make up data in the same format.

## Set up

You need Go 1.26+, Node 20+, pnpm 9 and Docker.

```sh
make bootstrap      # install deps, start Postgres, Electric, Mailpit, S3
make dev            # migrate, then run API (:8080), worker and web app (:5180)
```

[AGENTS.md](AGENTS.md) holds the conventions for people and coding agents alike. Read the sections for the part you are changing, above all "Money and ledger rules".

## What a change needs

- **Tests.** Anything that touches money, tax or the ledger starts with a failing test against a real Postgres. Every endpoint has an integration test.
- **Both languages.** Every string in the web app is in the Indonesian and English dictionaries (`packages/i18n`).
- **Generated code.** After changing `internal/db/queries` or a migration, run `make sqlc` (needs [sqlc](https://sqlc.dev)). Don't edit the output.
- **Migrations** have a working `-- +goose Down`, and new `NOT NULL` columns have a default.
- **Your own work.** Don't copy code, wording, layouts or assets from other products, and don't name other accounting products in the repo.

Check before you push:

```sh
make test-go
pnpm typecheck && pnpm lint && pnpm test
```

## Pull requests

Keep a pull request to one topic. Say what changed, why, and how you checked it. Pull requests are squashed when merged, so the title becomes the commit message.

By contributing you agree that your work is licensed under the [AGPL-3.0](LICENSE).

## Adding a bank statement layout

Layouts are in `apps/api/internal/banking/statement/statement.go`. Add a profile with the column names, a made-up sample in `testdata/`, and a test that checks dates, amounts, balances and automatic detection.
