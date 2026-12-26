package models

import (
	"time"

	"github.com/google/uuid"
)

// DashboardSummary é o resumo do mês de referência para o dashboard. Valores em centavos.
type DashboardSummary struct {
	Month              string                       `json:"month"`
	Totals             DashboardTotals              `json:"totals"`
	DueSoon            DashboardDueSoon             `json:"due_soon"`
	Monthly            []DashboardMonth             `json:"monthly"`
	ExpensesByCategory []DashboardCategoryExpense   `json:"expenses_by_category"`
	RecentTransactions []DashboardRecentTransaction `json:"recent_transactions"`
}

type DashboardTotals struct {
	IncomeCents  int64 `json:"income_cents"`
	ExpenseCents int64 `json:"expense_cents"`
	BalanceCents int64 `json:"balance_cents"`
}

// DashboardDueSoon soma despesas não pagas com vencimento entre hoje e hoje+Days (fuso America/Sao_Paulo).
// Items traz as próximas (até 5), do vencimento mais próximo para o mais distante.
type DashboardDueSoon struct {
	Days        int                `json:"days"`
	Count       int                `json:"count"`
	AmountCents int64              `json:"amount_cents"`
	Items       []DashboardDueItem `json:"items"`
}

// DashboardDueItem é uma despesa a vencer. Em parcelado, id é o do lançamento e cada parcela aparece como item.
type DashboardDueItem struct {
	ID          uuid.UUID `json:"id"`
	Description string    `json:"description"`
	DueDate     time.Time `json:"due_date"`
	AmountCents int64     `json:"amount_cents"`
}

type DashboardMonth struct {
	Month        string `json:"month"`
	IncomeCents  int64  `json:"income_cents"`
	ExpenseCents int64  `json:"expense_cents"`
}

type DashboardCategoryExpense struct {
	CategoryID  uuid.UUID `json:"category_id"`
	Name        string    `json:"name"`
	Color       string    `json:"color"`
	AmountCents int64     `json:"amount_cents"`
}

// DashboardRecentTransaction traz o valor total do lançamento, como em GET /transaction.
type DashboardRecentTransaction struct {
	ID              uuid.UUID       `json:"id"`
	TransactionDate time.Time       `json:"transaction_date"`
	Description     string          `json:"description"`
	CategoryName    string          `json:"category_name"`
	Type            TransactionType `json:"type"`
	AmountCents     int64           `json:"amount_cents"`
}
