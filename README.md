# Notulen

Open-source accounting for Indonesian businesses. Double-entry books, PPN and PPh, and Coretax-ready exports, in Bahasa Indonesia and English.

- **Free and open source** (AGPL-3.0): unlimited users, self-host it, or use the hosted cloud at [notulen.id](https://notulen.id).
- **Notulen Pro** on the hosted cloud: email from your own domain, no Notulen branding, write access for AI agents and more storage. Invoice pages on your own domain are coming soon.

Notulen keeps the books and hands clean data to whoever files your tax. It produces Coretax-ready XML, e-Bupot data and tax reports; it does not file tax for you.

## What's inside

| Area | |
|---|---|
| Ledger | Chart of accounts, journals, opening balances, account mapping, lock dates, year-end close |
| Sales | Quotes, orders, deliveries, invoices, payments, returns, down payments, public invoice page |
| Purchases | Orders, goods receipts, bills, payments, returns, invoice exchange (tukar faktur) |
| Cash and bank | Expenses, transfers, cheque and giro, statement import, reconciliation |
| Inventory | Products and services, units, warehouses, transfers, stock counts, FIFO and average cost |
| Fixed assets | Commercial and fiscal books, disposal |
| Tax | PPN 11/12 with transaction codes 01–10, NSFP, NPWP/NIK/NITKU, PPh withholding slips, Coretax XML |
| Reports | Balance sheet, profit and loss, cash flow, trial balance, general ledger, ageing, sales and purchases, stock |
| Access | Roles and permissions, accountant view across clients, audit trail |
| Import | From the spreadsheet exports of other accounting apps |
| AI | MCP server: read on Free, read and write on Pro |

## Stack

Go API (chi, pgx, sqlc, goose, River) on PostgreSQL, ElectricSQL for live sync, and a React app (Vite, TanStack Router, Tailwind) that runs on Cloudflare Workers.

## Run it locally

Requirements: Go 1.26+, Node 20+, pnpm 9, Docker.

```sh
make bootstrap      # install deps, start Postgres, Electric, Mailpit, S3
make dev            # migrate, then run API (:8080), worker and web app (:5180)
```

Mail sent in development shows up in Mailpit at http://localhost:8026.

## Self-hosting

See [docs/self-hosting.md](docs/self-hosting.md). The stack is Postgres (with `wal_level=logical`), ElectricSQL, and one Docker image that runs the API, worker or migrations.

## Contributing

Bug reports and pull requests are welcome: start with [CONTRIBUTING.md](CONTRIBUTING.md). Report security problems privately, as described in [SECURITY.md](SECURITY.md).

## License

[AGPL-3.0](LICENSE). If you run a modified Notulen as a service, you must publish your changes. Notulen is built by [Kugie](https://kugie.app).
