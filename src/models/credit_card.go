package models

import (
	"time"

	"github.com/google/uuid"
)

// CreditCard é um cartão de crédito do usuário. Lançamentos com payment_method credit_card referenciam um cartão.
type CreditCard struct {
	ID         uuid.UUID  `json:"id"`
	UserID     uuid.UUID  `json:"user_id"`
	Name       string     `json:"name"`
	LastFour   *string    `json:"last_four"`   // Últimos 4 dígitos do cartão; só para diferenciar cartões. Null quando não informado
	ClosingDay int        `json:"closing_day"` // Dia do fechamento da fatura (1-31)
	DueDay     int        `json:"due_day"`     // Dia do vencimento da fatura (1-31)
	LimitCents *int64     `json:"limit_cents"` // Limite em centavos; null quando não informado
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  *time.Time `json:"updated_at,omitempty"`
}

// CreditCardInput é o payload de criação e substituição. Não inclui campos gerados pelo servidor.
type CreditCardInput struct {
	UserID     uuid.UUID `json:"-"`
	Name       string    `json:"name"`
	LastFour   *string   `json:"last_four"`
	ClosingDay int       `json:"closing_day"`
	DueDay     int       `json:"due_day"`
	LimitCents *int64    `json:"limit_cents"`
}

// CreditCardSummary é a situação de um cartão no mês: fatura do mês e limite usado (todas as parcelas em aberto).
type CreditCardSummary struct {
	CreditCardID        uuid.UUID `json:"credit_card_id"`
	Name                string    `json:"name"`
	LastFour            *string   `json:"last_four"`
	ClosingDay          int       `json:"closing_day"`
	DueDay              int       `json:"due_day"`
	LimitCents          *int64    `json:"limit_cents"`
	InvoiceMonth        string    `json:"invoice_month"`
	ClosingDate         string    `json:"closing_date"`
	DueDate             string    `json:"due_date"`
	InvoiceTotalCents   int64     `json:"invoice_total_cents"`
	InvoicePaidCents    int64     `json:"invoice_paid_cents"`
	InvoiceStatus       string    `json:"invoice_status"`
	InstallmentsCount   int       `json:"installments_count"`
	UsedLimitCents      int64     `json:"used_limit_cents"`
	AvailableLimitCents *int64    `json:"available_limit_cents"`
	BestPurchaseDay     int       `json:"best_purchase_day"`
}

// CreditCardInvoiceHeader é o cabeçalho de uma fatura (cartão + mês de vencimento).
type CreditCardInvoiceHeader struct {
	CreditCardID      uuid.UUID  `json:"credit_card_id"`
	Name              string     `json:"name"`
	InvoiceMonth      string     `json:"invoice_month"`
	ClosingDate       string     `json:"closing_date"`
	DueDate           string     `json:"due_date"`
	TotalCents        int64      `json:"total_cents"`
	PaidCents         int64      `json:"paid_cents"`
	InstallmentsCount int        `json:"installments_count"`
	Status            string     `json:"status"`
	PaidDate          *time.Time `json:"paid_date"`
}

// CreditCardInvoiceItem é uma parcela que compõe a fatura.
type CreditCardInvoiceItem struct {
	TransactionID    uuid.UUID       `json:"transaction_id"`
	Description      string          `json:"description"`
	Type             TransactionType `json:"type"`
	CategoryID       uuid.UUID       `json:"category_id"`
	Number           int             `json:"number"`
	InstallmentCount int             `json:"installment_count"`
	AmountCents      int64           `json:"amount_cents"`
	PaidDate         *time.Time      `json:"paid_date"`
	PurchaseDate     time.Time       `json:"purchase_date"`
}

// CreditCardInvoice é a fatura com uma página de itens.
type CreditCardInvoice struct {
	CreditCardInvoiceHeader
	Items      []CreditCardInvoiceItem `json:"items"`
	Pagination InvoicePagination       `json:"pagination"`
}

// InvoicePagination descreve a página de itens; total_items conta a fatura inteira.
type InvoicePagination struct {
	Page       int `json:"page"`
	PageSize   int `json:"page_size"`
	TotalItems int `json:"total_items"`
	TotalPages int `json:"total_pages"`
}

// InvoicePaymentInput é o payload do PATCH de pagamento da fatura. paid_date em YYYY-MM-DD; null (ou ausente) desfaz.
type InvoicePaymentInput struct {
	PaidDate *string `json:"paid_date"`
}
