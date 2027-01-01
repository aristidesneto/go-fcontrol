package models

import (
	"time"

	"github.com/google/uuid"
)

type TransactionType string

const (
	IncomeTransaction   TransactionType = "income"   // Receita
	ExpenseTransaction  TransactionType = "expense"  // Despesa
	TransferTransaction TransactionType = "transfer" // Transferência entre contas
	RefundTransaction   TransactionType = "refund"   // Estorno de uma despesa; sempre ligado à compra original e somado com sinal negativo
)

type PaymentMethod string

const (
	CashPayment       PaymentMethod = "cash"          // Dinheiro
	BankTransfer      PaymentMethod = "bank_transfer" // Transferencia bancária
	CreditCardPayment PaymentMethod = "credit_card"   // Cartão de Crédito
	DebitCardPayment  PaymentMethod = "debit_card"    // Cartão de débito
	PixPayment        PaymentMethod = "pix"           // PIX
)

type Installment struct {
	Number       int        `json:"number"`                  // Nº da parcela (1, 2, 3...)
	DueDate      time.Time  `json:"due_date"`                // Data de vencimento
	AmountCents  int64      `json:"amount_cents"`            // Valor da parcela em centavos
	PaidDate     *time.Time `json:"paid_date,omitempty"`     // Data em que foi paga (se houver)
	InvoiceMonth string     `json:"invoice_month,omitempty"` // Fatura (YYYY-MM) da parcela; só com cartão
	Imported     bool       `json:"-"`                       // Valor informado pelo banco na importação; preservado em edições e reimportações
}

// TransactionInput é o payload de criação/alteração. Campos gerados pelo servidor
// (id, user_id, parcelas, datas de criação/alteração) não fazem parte dele.
type TransactionInput struct {
	CategoryID   uuid.UUID  `json:"category_id"`
	CreditCardID *uuid.UUID `json:"credit_card_id,omitempty"`
	InvoiceMonth string     `json:"invoice_month,omitempty"`

	Type            TransactionType `json:"type"`
	AmountCents     int64           `json:"amount_cents"`
	Description     string          `json:"description"`
	Notes           string          `json:"notes,omitempty"`
	PaymentMethod   PaymentMethod   `json:"payment_method"`
	TransactionDate time.Time       `json:"transaction_date"`
	DueDate         time.Time       `json:"due_date"`

	IsRecurring   bool       `json:"is_recurring"`
	RecurrenceEnd *time.Time `json:"recurrence_end,omitempty"`
	// Omitido ou 0 é aceito como compatibilidade e persistido como 1.
	InstallmentCount int `json:"installment_count,omitempty"`
}

// InstallmentPaymentInput é o payload de PATCH /transaction/:id/installments/:number. paid_date nulo desfaz o pagamento.
type InstallmentPaymentInput struct {
	PaidDate *time.Time `json:"paid_date"`
}

// RefundInput é o payload de POST /transaction/:id/refunds. Categoria, cartão e forma de pagamento
// são herdados da compra original; o cliente não os envia.
type RefundInput struct {
	AmountCents     int64     `json:"amount_cents"`
	Description     string    `json:"description"`
	Notes           string    `json:"notes,omitempty"`
	TransactionDate time.Time `json:"transaction_date"`
	DueDate         time.Time `json:"due_date"`
	// Mês de vencimento da fatura do estorno; só com compra no cartão.
	InvoiceMonth string `json:"invoice_month,omitempty"`
	// Omitido ou 0 é persistido como 1.
	InstallmentCount int `json:"installment_count,omitempty"`
}

type Transaction struct {
	ID         uuid.UUID `json:"id"`
	UserID     uuid.UUID `json:"user_id"`
	CategoryID uuid.UUID `json:"category_id"`
	// Cartão usado quando payment_method é credit_card
	CreditCardID *uuid.UUID `json:"credit_card_id,omitempty"`
	// Mês de vencimento informado para calcular as parcelas do cartão; não é persistido em transactions.
	InvoiceMonth string `json:"invoice_month,omitempty"`

	Type            TransactionType `json:"type"`             // Receita ou despesa
	AmountCents     int64           `json:"amount_cents"`     // Valor total em centavos
	Description     string          `json:"description"`      // Descrição
	Notes           string          `json:"notes,omitempty"`  // Observações
	PaymentMethod   PaymentMethod   `json:"payment_method"`   // Forma de pagamento
	TransactionDate time.Time       `json:"transaction_date"` // Data da despesa/receita
	DueDate         time.Time       `json:"due_date"`         // Vencimento da primeira parcela, derivado de installments

	// Recorrência
	IsRecurring   bool       `json:"is_recurring"`
	RecurrenceEnd *time.Time `json:"recurrence_end,omitempty"`
	// Série de recorrência: as ocorrências criadas juntas compartilham o mesmo recurrence_id; nulo sem recorrência
	RecurrenceID *uuid.UUID `json:"recurrence_id,omitempty"`
	// Compra estornada quando type é refund; nulo nos demais lançamentos
	RefundOfID *uuid.UUID `json:"refund_of_id,omitempty"`
	// Soma dos estornos da despesa em centavos; 0 nos demais lançamentos. Gerado pelo servidor.
	RefundedCents int64 `json:"refunded_cents"`

	// Número de parcelas, sempre pelo menos 1.
	InstallmentCount int           `json:"installment_count"`
	Installments     []Installment `json:"installments,omitempty"` // Parcelas geradas pelo servidor

	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`
}
