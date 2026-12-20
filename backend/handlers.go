package main

import (
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

type Server struct {
	db *sql.DB
}

// isoTime matches what Python produced: the column is TIMESTAMP WITHOUT TIME
// ZONE, so datetime.isoformat() emitted no offset.
const isoTime = "2006-01-02T15:04:05.000000"

// ── Response shapes ────────────────────────────────────────────────────────────

type originalDTO struct {
	Category   string `json:"category"`
	IsShared   bool   `json:"isShared"`
	Cardholder string `json:"cardholder"`
}

type txDTO struct {
	ID          int64              `json:"id"`
	InvoiceID   int64              `json:"invoice_id"`
	Date        string             `json:"date"`
	Description string             `json:"description"`
	Amount      float64            `json:"amount"`
	Cardholder  string             `json:"cardholder"`
	Category    string             `json:"category"`
	IsShared    bool               `json:"isShared"`
	Modified    bool               `json:"modified"`
	Owes        map[string]float64 `json:"owes"`
	Original    originalDTO        `json:"original"`
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

func owes(amount float64, cardholder string, isShared bool, persons []string) map[string]float64 {
	res := make(map[string]float64, len(persons))
	if len(persons) == 0 {
		return res
	}
	if !isShared {
		for _, p := range persons {
			res[p] = 0
		}
		if _, ok := res[cardholder]; ok {
			res[cardholder] = amount
		}
		return res
	}

	// Split in whole cents and hand the remainder to the first people in the
	// sorted list, so the shares always add up to the transaction amount.
	totalCents := int64(math.Round(amount * 100))
	count := int64(len(persons))
	base := totalCents / count
	remainder := totalCents % count
	step := int64(1)
	if remainder < 0 {
		step = -1
		remainder = -remainder
	}
	for i, p := range persons {
		cents := base
		if int64(i) < remainder {
			cents += step
		}
		res[p] = float64(cents) / 100
	}
	return res
}

func toDTO(t Transaction, persons []string) txDTO {
	return txDTO{
		ID:          t.ID,
		InvoiceID:   t.InvoiceID,
		Date:        t.Date,
		Description: t.Description,
		Amount:      t.Amount,
		Cardholder:  t.Cardholder,
		Category:    t.Category,
		IsShared:    t.IsShared,
		Modified:    t.Modified,
		Owes:        owes(t.Amount, t.Cardholder, t.IsShared, persons),
		Original: originalDTO{
			Category:   t.OrigCategory,
			IsShared:   t.OrigIsShared,
			Cardholder: t.OrigCardholder,
		},
	}
}

// ── Error helpers ──────────────────────────────────────────────────────────────

// detail mirrors FastAPI's {"detail": "..."} error body.
func detail(c *gin.Context, status int, msg string) {
	c.JSON(status, gin.H{"detail": msg})
}

func serverError(c *gin.Context, err error) {
	slog.Error("request failed", "path", c.FullPath(), "err", err)
	detail(c, http.StatusInternalServerError, "Internal server error")
}

func pathID(c *gin.Context, name string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil {
		detail(c, http.StatusUnprocessableEntity, "Invalid id")
		return 0, false
	}
	return id, true
}

// loadInvoiceTransactions resolves the invoice and its rows, writing a 404 when
// the invoice does not exist.
func (s *Server) loadInvoiceTransactions(c *gin.Context) (string, []Transaction, bool) {
	id, ok := pathID(c, "invoice_id")
	if !ok {
		return "", nil, false
	}
	exists, filename, err := invoiceExists(s.db, id)
	if err != nil {
		serverError(c, err)
		return "", nil, false
	}
	if !exists {
		detail(c, http.StatusNotFound, "Invoice not found")
		return "", nil, false
	}
	txs, err := listTransactions(s.db, id)
	if err != nil {
		serverError(c, err)
		return "", nil, false
	}
	return filename, txs, true
}

// ── Invoice endpoints ──────────────────────────────────────────────────────────

func (s *Server) uploadInvoice(c *gin.Context) {
	header, err := c.FormFile("file")
	if err != nil {
		detail(c, http.StatusUnprocessableEntity, `Expected a file upload in the "file" field.`)
		return
	}
	if !strings.HasSuffix(strings.ToLower(header.Filename), ".csv") {
		detail(c, http.StatusBadRequest, "Only CSV files are accepted.")
		return
	}

	f, err := header.Open()
	if err != nil {
		serverError(c, err)
		return
	}
	defer f.Close()

	data, err := io.ReadAll(f)
	if err != nil {
		serverError(c, err)
		return
	}

	parsed, err := ParseCSV(data)
	if err != nil {
		detail(c, http.StatusBadRequest, err.Error())
		return
	}

	inv, err := insertInvoice(s.db, header.Filename, parsed)
	if err != nil {
		serverError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"invoice_id":        inv.ID,
		"filename":          inv.Filename,
		"uploaded_at":       inv.UploadedAt.Format(isoTime),
		"transaction_count": len(parsed),
	})
}

func (s *Server) listInvoices(c *gin.Context) {
	rows, err := listInvoiceRows(s.db)
	if err != nil {
		serverError(c, err)
		return
	}

	out := []gin.H{}
	for _, r := range rows {
		out = append(out, gin.H{
			"id":                r.ID,
			"filename":          r.Filename,
			"uploaded_at":       r.UploadedAt.Format(isoTime),
			"transaction_count": r.TransactionCount,
		})
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) deleteInvoice(c *gin.Context) {
	id, ok := pathID(c, "invoice_id")
	if !ok {
		return
	}
	deleted, err := deleteInvoice(s.db, id)
	if err != nil {
		serverError(c, err)
		return
	}
	if !deleted {
		detail(c, http.StatusNotFound, "Invoice not found")
		return
	}
	c.Status(http.StatusNoContent)
}

// ── Transaction endpoints ──────────────────────────────────────────────────────

func (s *Server) getTransactions(c *gin.Context) {
	_, txs, ok := s.loadInvoiceTransactions(c)
	if !ok {
		return
	}
	persons, err := CardholderNames(s.db)
	if err != nil {
		serverError(c, err)
		return
	}
	out := make([]txDTO, 0, len(txs))
	for _, t := range txs {
		out = append(out, toDTO(t, persons))
	}
	c.JSON(http.StatusOK, out)
}

type txUpdate struct {
	IsShared   *bool   `json:"isShared"`
	Category   *string `json:"category"`
	Cardholder *string `json:"cardholder"`
}

func (s *Server) updateTransaction(c *gin.Context) {
	id, ok := pathID(c, "transaction_id")
	if !ok {
		return
	}

	var body txUpdate
	if err := c.ShouldBindJSON(&body); err != nil {
		detail(c, http.StatusUnprocessableEntity, "Invalid request body")
		return
	}

	if body.Category != nil {
		category := strings.TrimSpace(*body.Category)
		if category == "" {
			detail(c, http.StatusUnprocessableEntity, "Category cannot be empty")
			return
		}
		body.Category = &category
	}
	persons, err := CardholderNames(s.db)
	if err != nil {
		serverError(c, err)
		return
	}
	if body.Cardholder != nil && !slices.Contains(persons, *body.Cardholder) {
		detail(c, http.StatusUnprocessableEntity, fmt.Sprintf("Unknown cardholder %q", *body.Cardholder))
		return
	}

	t, err := getTransaction(s.db, id)
	if err != nil {
		serverError(c, err)
		return
	}
	if t == nil {
		detail(c, http.StatusNotFound, "Transaction not found")
		return
	}

	changed := false

	if body.Category != nil {
		t.Category = *body.Category
		changed = true
		// Changing category alone re-derives the shared flag.
		if body.IsShared == nil {
			t.IsShared = sharedDefault(t.Category)
		}
	}

	if body.IsShared != nil {
		t.IsShared = *body.IsShared
		changed = true
	}

	if body.Cardholder != nil {
		t.Cardholder = *body.Cardholder
		changed = true
	}

	if changed {
		t.Modified = t.Category != t.OrigCategory ||
			t.IsShared != t.OrigIsShared ||
			t.Cardholder != t.OrigCardholder
		if err := updateTransaction(s.db, t); err != nil {
			serverError(c, err)
			return
		}
	}

	c.JSON(http.StatusOK, toDTO(*t, persons))
}

// ── Summary ────────────────────────────────────────────────────────────────────

// categoryTotals aggregates per category, preserving first-appearance order so
// ties sort the same way Python's stable sort did.
func categoryTotals(txs []Transaction, persons []string) ([]string, map[string]map[string]float64) {
	var order []string
	totals := map[string]map[string]float64{}

	for _, t := range txs {
		e, seen := totals[t.Category]
		if !seen {
			e = map[string]float64{"total": 0}
			for _, p := range persons {
				e[p] = 0
			}
			totals[t.Category] = e
			order = append(order, t.Category)
		}
		e["total"] += t.Amount
		for p, v := range owes(t.Amount, t.Cardholder, t.IsShared, persons) {
			e[p] += v
		}
	}

	sort.SliceStable(order, func(i, j int) bool {
		return totals[order[i]]["total"] > totals[order[j]]["total"]
	})
	return order, totals
}

func personTotals(txs []Transaction, persons []string) map[string]float64 {
	out := map[string]float64{}
	for _, p := range persons {
		out[p] = 0
	}
	for _, t := range txs {
		for p, v := range owes(t.Amount, t.Cardholder, t.IsShared, persons) {
			out[p] += v
		}
	}
	return out
}

func (s *Server) getSummary(c *gin.Context) {
	_, txs, ok := s.loadInvoiceTransactions(c)
	if !ok {
		return
	}
	persons, err := CardholderNames(s.db)
	if err != nil {
		serverError(c, err)
		return
	}

	order, totals := categoryTotals(txs, persons)

	// byCategory is a list of [category, {total, <person>...}] pairs, matching
	// the shape Python's sorted(dict.items()) produced.
	byCategory := make([][]any, 0, len(order))
	for _, cat := range order {
		byCategory = append(byCategory, []any{cat, totals[cat]})
	}

	grand := 0.0
	for _, t := range txs {
		grand += t.Amount
	}

	c.JSON(http.StatusOK, gin.H{
		"byCategory":   byCategory,
		"personTotals": personTotals(txs, persons),
		"grandTotal":   round2(grand),
		"persons":      persons,
	})
}

// ── Meta ───────────────────────────────────────────────────────────────────────

func (s *Server) getMeta(c *gin.Context) {
	cardholders, err := CardholderNames(s.db)
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"categories":  AllCategories(),
		"cardholders": cardholders,
	})
}
