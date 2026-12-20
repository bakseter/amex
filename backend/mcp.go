package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The MCP server runs in this same process and talks to Postgres directly,
// rather than looping back through the REST API over HTTP.

type mcpTools struct{ db *sql.DB }

// mountMCP registers the streamable HTTP MCP endpoint on the router.
func mountMCP(r *gin.Engine, db *sql.DB, path string) {
	server := newMCPServer(db)
	handler := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server }, nil,
	)
	r.Any(path, gin.WrapH(handler))
}

func newMCPServer(db *sql.DB) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{
		Name:    "amex",
		Version: "0.1.0",
	}, nil)

	t := &mcpTools{db: db}

	mcp.AddTool(s, &mcp.Tool{
		Name: "list_invoices",
		Description: "List the uploaded Amex statements, newest first. " +
			"Call this first to find the invoice_id for a given month.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, t.listInvoices)

	mcp.AddTool(s, &mcp.Tool{
		Name: "get_invoice_summary",
		Description: "Totals for one statement by category, plus how much each person owes. " +
			"Shared transactions are always split evenly between the cardholders.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, t.getInvoiceSummary)

	mcp.AddTool(s, &mcp.Tool{
		Name: "get_invoice_transactions",
		Description: "Return every transaction on one statement, including its category, " +
			"shared flag, cardholder, who owes what, and the original parsed values " +
			"for edited transactions. Use this to read or review an invoice " +
			"before editing its transactions.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, t.getInvoiceTransactions)

	mcp.AddTool(s, &mcp.Tool{
		Name: "list_uncategorized",
		Description: "List transactions still in the Uncategorized category, grouped by merchant, " +
			"largest total first, with their transaction ids. Use this to find gaps before " +
			"assigning free-form category names with update_transactions.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, t.listUncategorized)

	mcp.AddTool(s, &mcp.Tool{
		Name: "update_transactions",
		Description: "Change the category, shared flag or cardholder of specific transactions. " +
			"Category can be any non-empty text. Send every change for an invoice in a single call; " +
			"it is applied all-or-nothing.",
		Annotations: &mcp.ToolAnnotations{IdempotentHint: true},
	}, t.updateTransactions)

	return s
}

// ── list_invoices ──────────────────────────────────────────────────────────────

type noArgs struct{}

type invoiceInfo struct {
	InvoiceID        int64  `json:"invoice_id"`
	Filename         string `json:"filename"`
	UploadedAt       string `json:"uploaded_at"`
	TransactionCount int    `json:"transaction_count"`
}

type listInvoicesOut struct {
	Invoices []invoiceInfo `json:"invoices"`
}

func (t *mcpTools) listInvoices(ctx context.Context, req *mcp.CallToolRequest, _ noArgs) (
	*mcp.CallToolResult, listInvoicesOut, error,
) {
	rows, err := listInvoiceRows(t.db)
	if err != nil {
		return nil, listInvoicesOut{}, err
	}

	out := listInvoicesOut{Invoices: []invoiceInfo{}}
	var b strings.Builder
	for _, r := range rows {
		out.Invoices = append(out.Invoices, invoiceInfo{
			InvoiceID:        r.ID,
			Filename:         r.Filename,
			UploadedAt:       r.UploadedAt.Format(isoTime),
			TransactionCount: r.TransactionCount,
		})
		fmt.Fprintf(&b, "invoice_id=%d  %s  (%d transactions, uploaded %s)\n",
			r.ID, r.Filename, r.TransactionCount, r.UploadedAt.Format("2006-01-02"))
	}
	if len(rows) == 0 {
		b.WriteString("No statements have been uploaded yet.")
	}

	return text(b.String()), out, nil
}

// ── get_invoice_summary ───────────────────────────────────────────────────────

type summaryArgs struct {
	InvoiceID int64 `json:"invoice_id" jsonschema:"id of the statement, from list_invoices"`
}

type categorySummary struct {
	Category string             `json:"category"`
	Total    float64            `json:"total"`
	Owes     map[string]float64 `json:"owes"`
}

type invoiceSummaryOut struct {
	InvoiceID    int64              `json:"invoice_id"`
	Filename     string             `json:"filename"`
	GrandTotal   float64            `json:"grand_total"`
	ByCategory   []categorySummary  `json:"by_category"`
	PersonTotals map[string]float64 `json:"person_totals"`
	Persons      []string           `json:"persons"`
	Currency     string             `json:"currency"`
}

func (t *mcpTools) getInvoiceSummary(ctx context.Context, req *mcp.CallToolRequest, in summaryArgs) (
	*mcp.CallToolResult, invoiceSummaryOut, error,
) {
	exists, filename, err := invoiceExists(t.db, in.InvoiceID)
	if err != nil {
		return nil, invoiceSummaryOut{}, err
	}
	if !exists {
		return nil, invoiceSummaryOut{}, fmt.Errorf("no invoice with id %d; call list_invoices to see valid ids", in.InvoiceID)
	}

	txs, err := listTransactions(t.db, in.InvoiceID)
	if err != nil {
		return nil, invoiceSummaryOut{}, err
	}
	persons, err := CardholderNames(t.db)
	if err != nil {
		return nil, invoiceSummaryOut{}, err
	}

	order, totals := categoryTotals(txs, persons)
	grand := 0.0
	for _, tx := range txs {
		grand += tx.Amount
	}
	out := invoiceSummaryOut{
		InvoiceID:    in.InvoiceID,
		Filename:     filename,
		GrandTotal:   round2(grand),
		ByCategory:   []categorySummary{},
		PersonTotals: map[string]float64{},
		Persons:      persons,
		Currency:     "NOK",
	}
	pt := personTotals(txs, persons)
	for _, p := range persons {
		out.PersonTotals[p] = round2(pt[p])
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%s (invoice_id=%d), %d transactions\n\n", filename, in.InvoiceID, len(txs))
	for _, cat := range order {
		total := round2(totals[cat]["total"])
		owesByPerson := map[string]float64{}
		for _, p := range persons {
			owesByPerson[p] = round2(totals[cat][p])
		}
		out.ByCategory = append(out.ByCategory, categorySummary{
			Category: cat,
			Total:    total,
			Owes:     owesByPerson,
		})
		fmt.Fprintf(&b, "%-26s %10.2f\n", cat, total)
	}
	fmt.Fprintf(&b, "%-26s %10.2f\n\n", "TOTAL", out.GrandTotal)
	for _, p := range persons {
		fmt.Fprintf(&b, "%s owes %.2f NOK\n", p, out.PersonTotals[p])
	}

	return text(b.String()), out, nil
}

// ── get_invoice_transactions ──────────────────────────────────────────────────

type invoiceTransactionsArgs struct {
	InvoiceID int64 `json:"invoice_id" jsonschema:"id of the statement, from list_invoices"`
}

type invoiceTransactionsOut struct {
	InvoiceID    int64   `json:"invoice_id"`
	Filename     string  `json:"filename"`
	Transactions []txDTO `json:"transactions"`
	Count        int     `json:"count"`
}

func (t *mcpTools) getInvoiceTransactions(ctx context.Context, req *mcp.CallToolRequest, in invoiceTransactionsArgs) (
	*mcp.CallToolResult, invoiceTransactionsOut, error,
) {
	exists, filename, err := invoiceExists(t.db, in.InvoiceID)
	if err != nil {
		return nil, invoiceTransactionsOut{}, err
	}
	if !exists {
		return nil, invoiceTransactionsOut{}, fmt.Errorf("no invoice with id %d; call list_invoices to see valid ids", in.InvoiceID)
	}

	txs, err := listTransactions(t.db, in.InvoiceID)
	if err != nil {
		return nil, invoiceTransactionsOut{}, err
	}
	persons, err := CardholderNames(t.db)
	if err != nil {
		return nil, invoiceTransactionsOut{}, err
	}

	out := invoiceTransactionsOut{
		InvoiceID:    in.InvoiceID,
		Filename:     filename,
		Transactions: make([]txDTO, 0, len(txs)),
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%s (invoice_id=%d), %d transactions\n\n", filename, in.InvoiceID, len(txs))
	for _, tx := range txs {
		dto := toDTO(tx, persons)
		out.Transactions = append(out.Transactions, dto)
		line := fmt.Sprintf("id=%-5d %s  %-34s %9.2f  %-22s %-9s %s\n",
			tx.ID, tx.Date, truncate(tx.Description, 34), tx.Amount,
			tx.Category, tx.Cardholder, sharedLabel(tx.IsShared))
		if tx.Modified {
			line = strings.TrimSuffix(line, "\n") + "  [edited: " + originalDiff(tx) + "]\n"
		}
		b.WriteString(line)
	}
	out.Count = len(out.Transactions)
	if out.Count == 0 {
		b.WriteString("This invoice has no transactions.")
	} else {
		b.WriteString("\nTotals owed (NOK):")
		for _, p := range persons {
			total := 0.0
			for _, tx := range txs {
				total += owes(tx.Amount, tx.Cardholder, tx.IsShared, persons)[p]
			}
			fmt.Fprintf(&b, "  %s %.2f", p, round2(total))
		}
		b.WriteString("\n")
	}

	return text(b.String()), out, nil
}

// ── list_uncategorized ────────────────────────────────────────────────────────

type uncategorizedArgs struct {
	InvoiceID int64 `json:"invoice_id,omitempty" jsonschema:"limit to one statement; omit or 0 for all statements"`
	Limit     int   `json:"limit,omitempty" jsonschema:"maximum merchant groups to return, default 40, maximum 200"`
}

type merchantGroup struct {
	Merchant       string   `json:"merchant"`
	Count          int      `json:"count"`
	Total          float64  `json:"total"`
	Examples       []string `json:"examples"`
	TransactionIDs []int64  `json:"transaction_ids"`
}

type uncategorizedOut struct {
	Merchants  []merchantGroup `json:"merchants"`
	TotalRows  int             `json:"total_rows"`
	TotalValue float64         `json:"total_value"`
	Truncated  bool            `json:"truncated"`
	Currency   string          `json:"currency"`
}

func (t *mcpTools) listUncategorized(ctx context.Context, req *mcp.CallToolRequest, in uncategorizedArgs) (
	*mcp.CallToolResult, uncategorizedOut, error,
) {
	limit := in.Limit
	if limit <= 0 {
		limit = 40
	}
	if limit > 200 {
		limit = 200
	}

	q := `SELECT id, description, amount FROM "transaction" WHERE category = 'Uncategorized'`
	var args []any
	if in.InvoiceID > 0 {
		q += ` AND invoice_id = $1`
		args = append(args, in.InvoiceID)
	}
	q += ` ORDER BY id`

	rows, err := t.db.Query(q, args...)
	if err != nil {
		return nil, uncategorizedOut{}, err
	}
	defer rows.Close()

	groups := map[string]*merchantGroup{}
	out := uncategorizedOut{Currency: "NOK", Merchants: []merchantGroup{}}

	for rows.Next() {
		var id int64
		var desc string
		var amount float64
		if err := rows.Scan(&id, &desc, &amount); err != nil {
			return nil, uncategorizedOut{}, err
		}

		key := merchantKey(desc)
		g, ok := groups[key]
		if !ok {
			g = &merchantGroup{Merchant: key}
			groups[key] = g
		}
		g.Count++
		g.Total = round2(g.Total + amount)
		g.TransactionIDs = append(g.TransactionIDs, id)
		if len(g.Examples) < 3 && !slices.Contains(g.Examples, desc) {
			g.Examples = append(g.Examples, desc)
		}

		out.TotalRows++
		out.TotalValue = round2(out.TotalValue + amount)
	}
	if err := rows.Err(); err != nil {
		return nil, uncategorizedOut{}, err
	}

	for _, g := range groups {
		slices.Sort(g.TransactionIDs)
		out.Merchants = append(out.Merchants, *g)
	}
	sort.Slice(out.Merchants, func(i, j int) bool {
		if out.Merchants[i].Total != out.Merchants[j].Total {
			return out.Merchants[i].Total > out.Merchants[j].Total
		}
		return out.Merchants[i].Merchant < out.Merchants[j].Merchant
	})
	if len(out.Merchants) > limit {
		out.Merchants = out.Merchants[:limit]
		out.Truncated = true
	}

	var b strings.Builder
	if out.TotalRows == 0 {
		b.WriteString("Nothing is uncategorized.")
	} else {
		fmt.Fprintf(&b, "%d uncategorized transactions worth %.2f NOK, in %d merchant groups:\n\n",
			out.TotalRows, out.TotalValue, len(groups))
		for _, g := range out.Merchants {
			fmt.Fprintf(&b, "%-28s %3d × %9.2f  ids=%v\n    e.g. %s\n",
				truncate(g.Merchant, 28), g.Count, g.Total, g.TransactionIDs,
				strings.Join(g.Examples, " | "))
		}
	}
	if out.Truncated {
		fmt.Fprintf(&b, "\nShowing the top %d groups; raise limit to see more.\n", limit)
	}

	return text(b.String()), out, nil
}

// ── update_transactions ───────────────────────────────────────────────────────

type txUpdateArg struct {
	TransactionID int64  `json:"transaction_id" jsonschema:"id from get_invoice_transactions"`
	Category      string `json:"category,omitempty" jsonschema:"new category name, any non-empty text; omit to leave unchanged"`
	Cardholder    string `json:"cardholder,omitempty" jsonschema:"new cardholder; omit to leave unchanged"`
	IsShared      *bool  `json:"is_shared,omitempty" jsonschema:"true to split evenly between the cardholders, false for the cardholder alone; omit to leave unchanged or use the category default when changing category"`
}

type batchUpdateArgs struct {
	Updates []txUpdateArg `json:"updates" jsonschema:"all the changes to make; applied together or not at all"`
}

type batchUpdateOut struct {
	Updated      int     `json:"updated"`
	Transactions []txDTO `json:"transactions"`
}

func (t *mcpTools) updateTransactions(ctx context.Context, req *mcp.CallToolRequest, in batchUpdateArgs) (
	*mcp.CallToolResult, batchUpdateOut, error,
) {
	if len(in.Updates) == 0 {
		return nil, batchUpdateOut{}, fmt.Errorf("no updates given")
	}
	if len(in.Updates) > 500 {
		return nil, batchUpdateOut{}, fmt.Errorf("too many updates in one call (%d, max 500)", len(in.Updates))
	}

	// Validate and load inside one database transaction, so a typo in the last
	// entry does not leave the first forty applied and every read sees a stable
	// snapshot. Repeated ids are merged in the order they appear.
	persons, err := CardholderNames(t.db)
	if err != nil {
		return nil, batchUpdateOut{}, err
	}

	dbTransaction, err := t.db.Begin()
	if err != nil {
		return nil, batchUpdateOut{}, err
	}
	defer dbTransaction.Rollback()

	byID := map[int64]*Transaction{}
	txs := make([]*Transaction, 0, len(in.Updates))
	for _, u := range in.Updates {
		if u.Category == "" && u.Cardholder == "" && u.IsShared == nil {
			return nil, batchUpdateOut{}, fmt.Errorf("transaction %d: nothing to change", u.TransactionID)
		}
		category := strings.TrimSpace(u.Category)
		if u.Category != "" && category == "" {
			return nil, batchUpdateOut{}, fmt.Errorf("transaction %d: category cannot be empty", u.TransactionID)
		}
		if u.Cardholder != "" && !slices.Contains(persons, u.Cardholder) {
			return nil, batchUpdateOut{}, fmt.Errorf("transaction %d: unknown cardholder %q", u.TransactionID, u.Cardholder)
		}

		tx, ok := byID[u.TransactionID]
		if !ok {
			tx, err = getTransaction(dbTransaction, u.TransactionID)
			if err != nil {
				return nil, batchUpdateOut{}, err
			}
			if tx == nil {
				return nil, batchUpdateOut{}, fmt.Errorf("no transaction with id %d", u.TransactionID)
			}
			byID[u.TransactionID] = tx
			txs = append(txs, tx)
		}

		if category != "" {
			tx.Category = category
			if u.IsShared == nil {
				tx.IsShared = sharedDefault(tx.Category)
			}
		}
		if u.IsShared != nil {
			tx.IsShared = *u.IsShared
		}
		if u.Cardholder != "" {
			tx.Cardholder = u.Cardholder
		}
		tx.Modified = tx.Category != tx.OrigCategory ||
			tx.IsShared != tx.OrigIsShared ||
			tx.Cardholder != tx.OrigCardholder
	}

	for _, tx := range txs {
		if err := updateTransaction(dbTransaction, tx); err != nil {
			return nil, batchUpdateOut{}, err
		}
	}
	if err := dbTransaction.Commit(); err != nil {
		return nil, batchUpdateOut{}, err
	}

	out := batchUpdateOut{Transactions: make([]txDTO, 0, len(txs))}
	var b strings.Builder
	for _, tx := range txs {
		dto := toDTO(*tx, persons)
		out.Transactions = append(out.Transactions, dto)
		fmt.Fprintf(&b, "id=%-5d %-34s → %s (%s)\n",
			tx.ID, truncate(tx.Description, 34), tx.Category, sharedLabel(tx.IsShared))
	}
	out.Updated = len(out.Transactions)

	return text(fmt.Sprintf("Updated %d transactions.\n\n%s", out.Updated, b.String())), out, nil
}

// ── helpers ────────────────────────────────────────────────────────────────────

var (
	nonAlnum = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	hasDigit = regexp.MustCompile(`\d`)
)

// merchantKey collapses noisy store numbers so the same merchant groups
// together, e.g. "Kiwi 381 Oslo" and "Kiwi 220 Oslo".
func merchantKey(description string) string {
	s := strings.ToLower(description)
	s = nonAlnum.ReplaceAllString(s, " ")

	var words []string
	for _, w := range strings.Fields(s) {
		if hasDigit.MatchString(w) {
			continue
		}
		words = append(words, w)
	}
	if len(words) > 3 {
		words = words[:3]
	}
	if len(words) == 0 {
		return strings.TrimSpace(description)
	}
	return strings.Join(words, " ")
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: s}},
	}
}

// originalDiff describes what changed from the transaction's parsed snapshot.
func originalDiff(tx Transaction) string {
	var parts []string
	if tx.Category != tx.OrigCategory {
		parts = append(parts, fmt.Sprintf("category %s → %s", tx.OrigCategory, tx.Category))
	}
	if tx.IsShared != tx.OrigIsShared {
		parts = append(parts, fmt.Sprintf("split %s → %s", sharedLabel(tx.OrigIsShared), sharedLabel(tx.IsShared)))
	}
	if tx.Cardholder != tx.OrigCardholder {
		parts = append(parts, fmt.Sprintf("cardholder %s → %s", tx.OrigCardholder, tx.Cardholder))
	}
	return strings.Join(parts, "; ")
}

func sharedLabel(shared bool) string {
	if shared {
		return "shared"
	}
	return "personal"
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
