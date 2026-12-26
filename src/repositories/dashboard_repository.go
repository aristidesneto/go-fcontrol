package repositories

import (
	"context"
	"fmt"
	"go-fcontrol-api/src/models"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// dashboardPartsCTE gera uma linha por parcela e uma por lançamento sem parcelas, com o mês de competência.
// A regra é a de listTransactionsSQL: parcela vale pela fatura ou pelo vencimento; lançamento sem parcelas
// vale pela fatura ou pela data da compra. O fuso é America/Sao_Paulo, como em services.financeLocation.
const dashboardPartsCTE = `
WITH parts AS (
	SELECT t.id AS transaction_id, t.category_id, t.type,
	       i.amount_cents, i.due_date, i.paid_date,
	       COALESCE(i.invoice_month::text, to_char(i.due_date AT TIME ZONE 'America/Sao_Paulo', 'YYYY-MM')) AS month
	FROM transactions t
	JOIN installments i ON i.transaction_id = t.id
	WHERE t.user_id = $1
	UNION ALL
	SELECT t.id, t.category_id, t.type,
	       t.amount_cents, t.due_date, t.paid_date,
	       COALESCE(t.invoice_month::text, to_char(t.transaction_date AT TIME ZONE 'America/Sao_Paulo', 'YYYY-MM'))
	FROM transactions t
	WHERE t.user_id = $1
	  AND NOT EXISTS (SELECT 1 FROM installments i WHERE i.transaction_id = t.id)
)`

const dashboardMonthlySQL = dashboardPartsCTE + `
SELECT month, type, SUM(amount_cents)::bigint
FROM parts
WHERE month BETWEEN $2 AND $3 AND type IN ('income', 'expense')
GROUP BY month, type`

const dashboardDueSoonSQL = dashboardPartsCTE + `
SELECT COUNT(*), COALESCE(SUM(amount_cents), 0)::bigint
FROM parts
WHERE type = 'expense' AND paid_date IS NULL AND due_date >= $2 AND due_date < $3`

const dashboardDueItemsSQL = dashboardPartsCTE + `
SELECT p.transaction_id, t.description, p.due_date, p.amount_cents
FROM parts p
JOIN transactions t ON t.id = p.transaction_id
WHERE p.type = 'expense' AND p.paid_date IS NULL AND p.due_date >= $2 AND p.due_date < $3
ORDER BY p.due_date, p.transaction_id
LIMIT $4`

const dashboardExpensesByCategorySQL = dashboardPartsCTE + `
SELECT p.category_id, c.name, c.color, SUM(p.amount_cents)::bigint
FROM parts p
JOIN categories c ON c.id = p.category_id
WHERE p.month = $2 AND p.type = 'expense'
GROUP BY p.category_id, c.name, c.color
ORDER BY SUM(p.amount_cents) DESC, c.name`

// dashboardRecentSQL usa o valor total do lançamento, igual a GET /transaction.
const dashboardRecentSQL = dashboardPartsCTE + `
SELECT t.id, t.transaction_date, t.description, c.name, t.type, t.amount_cents
FROM transactions t
JOIN categories c ON c.id = t.category_id
WHERE t.user_id = $1 AND t.type IN ('income', 'expense')
  AND t.id IN (SELECT transaction_id FROM parts WHERE month = $2)
ORDER BY t.transaction_date DESC, t.created_at DESC
LIMIT $3`

// MonthlySum é o total de receitas ou despesas de um mês de competência.
type MonthlySum struct {
	Month       string
	Type        models.TransactionType
	AmountCents int64
}

type DashboardRepository struct {
	db *pgxpool.Pool
}

func NewDashboardRepository(db *pgxpool.Pool) *DashboardRepository {
	return &DashboardRepository{db: db}
}

// MonthlySums soma receitas e despesas por mês de competência em [from, to] (YYYY-MM, inclusive).
func (r *DashboardRepository) MonthlySums(ctx context.Context, userID uuid.UUID, from, to string) ([]MonthlySum, error) {
	rows, err := r.db.Query(ctx, dashboardMonthlySQL, userID, from, to)
	if err != nil {
		return nil, fmt.Errorf("monthly sums: %w", err)
	}
	defer rows.Close()

	sums := make([]MonthlySum, 0, 24)
	for rows.Next() {
		var s MonthlySum
		if err := rows.Scan(&s.Month, &s.Type, &s.AmountCents); err != nil {
			return nil, fmt.Errorf("scan monthly sum: %w", err)
		}
		sums = append(sums, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("monthly sums: %w", err)
	}
	return sums, nil
}

// DueSoon soma despesas sem pagamento com vencimento em [from, to). Days é preenchido pelo service.
func (r *DashboardRepository) DueSoon(ctx context.Context, userID uuid.UUID, from, to time.Time) (models.DashboardDueSoon, error) {
	var due models.DashboardDueSoon
	var count int64
	if err := r.db.QueryRow(ctx, dashboardDueSoonSQL, userID, from, to).Scan(&count, &due.AmountCents); err != nil {
		return models.DashboardDueSoon{}, fmt.Errorf("due soon: %w", err)
	}
	due.Count = int(count)
	return due, nil
}

// DueSoonItems lista até limit despesas não pagas com vencimento em [from, to), do mais próximo para o mais distante.
func (r *DashboardRepository) DueSoonItems(ctx context.Context, userID uuid.UUID, from, to time.Time, limit int) ([]models.DashboardDueItem, error) {
	rows, err := r.db.Query(ctx, dashboardDueItemsSQL, userID, from, to, limit)
	if err != nil {
		return nil, fmt.Errorf("due items: %w", err)
	}
	defer rows.Close()

	items := make([]models.DashboardDueItem, 0, limit)
	for rows.Next() {
		var it models.DashboardDueItem
		if err := rows.Scan(&it.ID, &it.Description, &it.DueDate, &it.AmountCents); err != nil {
			return nil, fmt.Errorf("scan due item: %w", err)
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("due items: %w", err)
	}
	return items, nil
}

// ExpensesByCategory devolve as despesas do mês agrupadas por categoria, da maior para a menor.
func (r *DashboardRepository) ExpensesByCategory(ctx context.Context, userID uuid.UUID, month string) ([]models.DashboardCategoryExpense, error) {
	rows, err := r.db.Query(ctx, dashboardExpensesByCategorySQL, userID, month)
	if err != nil {
		return nil, fmt.Errorf("expenses by category: %w", err)
	}
	defer rows.Close()

	expenses := make([]models.DashboardCategoryExpense, 0)
	for rows.Next() {
		var e models.DashboardCategoryExpense
		if err := rows.Scan(&e.CategoryID, &e.Name, &e.Color, &e.AmountCents); err != nil {
			return nil, fmt.Errorf("scan category expense: %w", err)
		}
		expenses = append(expenses, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("expenses by category: %w", err)
	}
	return expenses, nil
}

// RecentTransactions devolve os lançamentos de receita e despesa do mês, mais recentes primeiro.
func (r *DashboardRepository) RecentTransactions(ctx context.Context, userID uuid.UUID, month string, limit int) ([]models.DashboardRecentTransaction, error) {
	rows, err := r.db.Query(ctx, dashboardRecentSQL, userID, month, limit)
	if err != nil {
		return nil, fmt.Errorf("recent transactions: %w", err)
	}
	defer rows.Close()

	recent := make([]models.DashboardRecentTransaction, 0, limit)
	for rows.Next() {
		var t models.DashboardRecentTransaction
		if err := rows.Scan(&t.ID, &t.TransactionDate, &t.Description, &t.CategoryName, &t.Type, &t.AmountCents); err != nil {
			return nil, fmt.Errorf("scan recent transaction: %w", err)
		}
		recent = append(recent, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("recent transactions: %w", err)
	}
	return recent, nil
}
