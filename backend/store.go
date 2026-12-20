package main

import (
	"database/sql"
	"log/slog"
	"strings"
	"time"
)

// Table names match the SQLAlchemy models so an existing database keeps working.
// "transaction" is a reserved word in Postgres, so it is always quoted.
const schema = `
CREATE TABLE IF NOT EXISTS invoice (
    id          SERIAL PRIMARY KEY,
    filename    TEXT NOT NULL,
    uploaded_at TIMESTAMP NOT NULL DEFAULT (now() AT TIME ZONE 'utc')
);

CREATE TABLE IF NOT EXISTS "transaction" (
    id              SERIAL PRIMARY KEY,
    invoice_id      INTEGER NOT NULL REFERENCES invoice(id),
    "date"          TEXT NOT NULL,
    description     TEXT NOT NULL,
    amount          DOUBLE PRECISION NOT NULL,
    cardholder      TEXT NOT NULL,
    category        TEXT NOT NULL,
    is_shared       BOOLEAN NOT NULL DEFAULT FALSE,
    modified        BOOLEAN NOT NULL DEFAULT FALSE,
    orig_category   TEXT NOT NULL,
    orig_is_shared  BOOLEAN NOT NULL,
    orig_cardholder TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS ix_transaction_invoice_id ON "transaction" (invoice_id);

-- Restore original snapshot columns for databases created while they were
-- absent. Legacy columns and tables from removed features are left in place so
-- startup never destroys existing data.
ALTER TABLE "transaction" ADD COLUMN IF NOT EXISTS modified BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE "transaction" ALTER COLUMN modified SET DEFAULT FALSE;
ALTER TABLE "transaction" ADD COLUMN IF NOT EXISTS orig_category TEXT;
ALTER TABLE "transaction" ADD COLUMN IF NOT EXISTS orig_is_shared BOOLEAN;
ALTER TABLE "transaction" ADD COLUMN IF NOT EXISTS orig_cardholder TEXT;
UPDATE "transaction" SET orig_category = category WHERE orig_category IS NULL;
UPDATE "transaction" SET orig_is_shared = is_shared WHERE orig_is_shared IS NULL;
UPDATE "transaction" SET orig_cardholder = cardholder WHERE orig_cardholder IS NULL;
ALTER TABLE "transaction" ALTER COLUMN orig_category SET NOT NULL;
ALTER TABLE "transaction" ALTER COLUMN orig_is_shared SET NOT NULL;
ALTER TABLE "transaction" ALTER COLUMN orig_cardholder SET NOT NULL;

-- Earlier schemas required pdf_data, which is no longer written. Keep any
-- stored bytes but make the column nullable so new uploads work.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM information_schema.columns
        WHERE table_schema = current_schema()
          AND table_name = 'invoice'
          AND column_name = 'pdf_data'
    ) THEN
        ALTER TABLE invoice ALTER COLUMN pdf_data DROP NOT NULL;
    END IF;
END $$;
`

type Invoice struct {
	ID         int64
	Filename   string
	UploadedAt time.Time
}

// InvoiceRow is an invoice plus its transaction count.
type InvoiceRow struct {
	ID               int64
	Filename         string
	UploadedAt       time.Time
	TransactionCount int
}

func listInvoiceRows(db *sql.DB) ([]InvoiceRow, error) {
	rows, err := db.Query(`
		SELECT i.id, i.filename, i.uploaded_at, COUNT(t.id)
		FROM invoice i
		LEFT JOIN "transaction" t ON t.invoice_id = i.id
		GROUP BY i.id, i.filename, i.uploaded_at
		ORDER BY i.uploaded_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []InvoiceRow{}
	for rows.Next() {
		var r InvoiceRow
		if err := rows.Scan(&r.ID, &r.Filename, &r.UploadedAt, &r.TransactionCount); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type Transaction struct {
	ID             int64
	InvoiceID      int64
	Date           string
	Description    string
	Amount         float64
	Cardholder     string
	Category       string
	IsShared       bool
	Modified       bool
	OrigCategory   string
	OrigIsShared   bool
	OrigCardholder string
}

const txColumns = `id, invoice_id, "date", description, amount, cardholder,
                   category, is_shared, modified, orig_category, orig_is_shared,
                   orig_cardholder`

func scanTransaction(s interface{ Scan(...any) error }) (Transaction, error) {
	var t Transaction
	err := s.Scan(&t.ID, &t.InvoiceID, &t.Date, &t.Description, &t.Amount,
		&t.Cardholder, &t.Category, &t.IsShared, &t.Modified,
		&t.OrigCategory, &t.OrigIsShared, &t.OrigCardholder)
	return t, err
}

// invoiceExists avoids pulling the whole invoice row when we only need the name.
func invoiceExists(db *sql.DB, id int64) (bool, string, error) {
	var filename string
	err := db.QueryRow(`SELECT filename FROM invoice WHERE id = $1`, id).Scan(&filename)
	if err == sql.ErrNoRows {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	return true, filename, nil
}

// listTransactions returns an invoice's rows ordered by id, which is insertion
// order and therefore already sorted by (date, cardholder) from parse time.
func listTransactions(db *sql.DB, invoiceID int64) ([]Transaction, error) {
	rows, err := db.Query(
		`SELECT `+txColumns+` FROM "transaction" WHERE invoice_id = $1 ORDER BY id`,
		invoiceID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Transaction
	for rows.Next() {
		t, err := scanTransaction(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// CardholderNames returns the distinct cardholders found in uploaded CSV rows,
// sorted for a stable column order. It reads the immutable parsed snapshot so
// editing or deleting transactions cannot remove a person from the list.
func CardholderNames(db *sql.DB) ([]string, error) {
	rows, err := db.Query(`SELECT DISTINCT orig_cardholder FROM "transaction" ORDER BY orig_cardholder`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

type queryRower interface {
	QueryRow(query string, args ...any) *sql.Row
}

// getTransaction returns nil (and no error) when the transaction does not exist.
func getTransaction(db queryRower, id int64) (*Transaction, error) {
	row := db.QueryRow(`SELECT `+txColumns+` FROM "transaction" WHERE id = $1`, id)
	t, err := scanTransaction(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// canonicalizeCardholders upgrades legacy single-token cardholder labels when a
// newly parsed name starts with that token, e.g. "Jon" -> "John Smith".
// Only the parsed snapshot and untouched current labels are rewritten, so a
// deliberate cardholder edit is preserved.
func canonicalizeCardholders(tx *sql.Tx, parsed []ParsedTransaction) error {
	rows, err := tx.Query(`SELECT DISTINCT orig_cardholder FROM "transaction"`)
	if err != nil {
		return err
	}

	existing := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		existing[name] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}

	for _, p := range parsed {
		newName := p.Cardholder
		newKey := strings.ToLower(newName)
		best := ""
		bestLen := 0
		for old := range existing {
			oldKey := strings.ToLower(strings.TrimSpace(old))
			if oldKey == "" || oldKey == newKey || strings.Contains(oldKey, " ") {
				continue
			}
			if strings.HasPrefix(newKey, oldKey+" ") && len(oldKey) > bestLen {
				best = old
				bestLen = len(oldKey)
			}
		}
		if best == "" {
			continue
		}

		res, err := tx.Exec(
			`UPDATE "transaction"
			 SET orig_cardholder = $1,
			     cardholder = CASE WHEN cardholder = $2 THEN $1 ELSE cardholder END
			 WHERE orig_cardholder = $2`,
			newName, best,
		)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			slog.Info("migrated legacy cardholder", "from", best, "to", newName, "rows", n)
		}
		delete(existing, best)
		existing[newName] = true
	}
	return nil
}

func insertInvoice(db *sql.DB, filename string, parsed []ParsedTransaction) (*Invoice, error) {
	dbTransaction, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer dbTransaction.Rollback()

	var inv Invoice
	inv.Filename = filename
	err = dbTransaction.QueryRow(
		`INSERT INTO invoice (filename, uploaded_at) VALUES ($1, $2)
		 RETURNING id, uploaded_at`,
		filename, time.Now().UTC(),
	).Scan(&inv.ID, &inv.UploadedAt)
	if err != nil {
		return nil, err
	}

	if err := canonicalizeCardholders(dbTransaction, parsed); err != nil {
		return nil, err
	}

	stmt, err := dbTransaction.Prepare(
		`INSERT INTO "transaction"
		 (invoice_id, "date", description, amount, cardholder, category, is_shared,
		  orig_category, orig_is_shared, orig_cardholder, modified)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,false)`,
	)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()

	for _, p := range parsed {
		_, err := stmt.Exec(inv.ID, p.Date, p.Description, p.Amount, p.Cardholder,
			p.Category, p.IsShared, p.Category, p.IsShared, p.Cardholder)
		if err != nil {
			return nil, err
		}
	}

	if err := dbTransaction.Commit(); err != nil {
		return nil, err
	}
	return &inv, nil
}

func deleteInvoice(db *sql.DB, id int64) (bool, error) {
	dbTransaction, err := db.Begin()
	if err != nil {
		return false, err
	}
	defer dbTransaction.Rollback()

	// Delete children explicitly: the old SQLAlchemy cascade was ORM-level, so an
	// existing database may not have ON DELETE CASCADE on the foreign key.
	if _, err := dbTransaction.Exec(`DELETE FROM "transaction" WHERE invoice_id = $1`, id); err != nil {
		return false, err
	}

	res, err := dbTransaction.Exec(`DELETE FROM invoice WHERE id = $1`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, nil
	}
	return true, dbTransaction.Commit()
}

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func updateTransaction(db execer, t *Transaction) error {
	_, err := db.Exec(
		`UPDATE "transaction"
		 SET category = $1, is_shared = $2, cardholder = $3, modified = $4
		 WHERE id = $5`,
		t.Category, t.IsShared, t.Cardholder, t.Modified, t.ID,
	)
	return err
}
