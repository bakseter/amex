# amex-backend

Reads Amex CSV exports.

## Run

```bash
cd amex-go
go mod tidy
DATABASE_URL="postgresql://postgres:postgres@localhost:5432/invoices" go run .
```

Env vars: `DATABASE_URL` (same default as the Python app), `PORT` (default 8000),
`CORS_ORIGINS` (comma-separated, default `http://localhost:5173,http://127.0.0.1:5173`,
`*` allows all).

Upload:

```bash
curl -F "file=@statement.csv" http://localhost:8000/api/invoices
```

## Endpoints

| Method | Path                              | Notes                              |
| ------ | --------------------------------- | ---------------------------------- |
| POST   | `/api/invoices`                   | multipart field `file`, `.csv`     |
| GET    | `/api/invoices`                   |                                    |
| DELETE | `/api/invoices/{id}`              | 204                                |
| GET    | `/api/invoices/{id}/transactions` |                                    |
| PATCH  | `/api/transactions/{id}`          | `{isShared, category, cardholder}` |
| GET    | `/api/invoices/{id}/summary`      |                                    |
| GET    | `/api/meta`                       |                                    |

## Schema

Tables `invoice` and `"transaction"` keep the SQLAlchemy names and columns, so an
existing database keeps working. Startup restores the original snapshot columns
(`orig_category`, `orig_is_shared`, `orig_cardholder`); edited transactions keep
their parsed values in these columns, and `modified` is true only while the
current values differ from that snapshot. API responses expose the snapshot as
`original`. Columns and tables from removed features are left in place rather
than dropped, and a legacy `invoice.pdf_data` column is only made nullable so
existing data is preserved.

## MCP server

The same binary serves MCP over streamable HTTP at `/mcp`, talking to Postgres
directly rather than calling its own REST API. Disable with `MCP_ENABLED=false`,
move it with `MCP_PATH`.

Tools:

- `list_invoices` — list uploaded statements, newest first.
- `get_invoice_summary` — totals by category and what each person owes.
- `get_invoice_transactions` — read every transaction on one invoice with its
  category, split, cardholder, who owes what, and the original parsed values
  for edited transactions.
- `list_uncategorized` — group uncategorized transactions by merchant with ids.
- `update_transactions` — edit category, split or cardholder for specific
  transactions, applied all-or-nothing in one call.

Inspect them locally:

```bash
npx @modelcontextprotocol/inspector
# connect to http://localhost:8000/mcp, transport "Streamable HTTP"
```

## CSV assumptions

- Columns looked up by header name: `Dato`, `Beskrivelse`, `Beløp`, `Kortmedlem`.
  English headers (`Date`, `Description`, `Amount`, `Card Member`) also work.
- Cardholder names come from the CSV's `Kortmedlem` column; none are hardcoded.
  Shared transactions are always split evenly, with leftover cents assigned
  deterministically so the shares add up to the transaction amount (50/50 for
  two cardholders apart from the odd cent). The cardholder list is derived from
  each transaction's parsed snapshot, so editing a transaction cannot remove a
  person. Databases created by earlier versions may still contain legacy
  cardholder labels alongside new `Kortmedlem` names and may need a one-time
  cleanup.
- `Dato` is parsed as `MM/DD/YYYY`; output keeps the old `dd.mm.yy` format.
- `Beløp` handles `1.234,56` and the Unicode minus (U+2212) Amex writes.
- Rows with an amount <= 0 are dropped, matching the PDF parser. Flip
  `SkipNonPositive` in `parse.go` to keep credits.
- Amex's own `Kategori` column is ignored; the regex rules in `parse.go` decide
  the initial category. Categories are not restricted to a fixed list — editing
  accepts any non-empty text, with the built-in names offered as suggestions.
