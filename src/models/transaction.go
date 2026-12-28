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
	Paid            *time.Time      `json:"paid"`

	IsRecurring      bool       `json:"is_recurring"`
	RecurrenceEnd    *time.Time `json:"recurrence_end,omitempty"`
	InstallmentCount int        `json:"installment_count,omitempty"`
}

type Transaction struct {
	ID         uuid.UUID `json:"id"`
	UserID     uuid.UUID `json:"user_id"`
	CategoryID uuid.UUID `json:"category_id"`
	// Cartão usado quando payment_method é credit_card
	CreditCardID *uuid.UUID `json:"credit_card_id,omitempty"`
	// Mês de vencimento da fatura (YYYY-MM) do lançamento com cartão; opcional, sem ele é calculado pela data da compra
	InvoiceMonth string `json:"invoice_month,omitempty"`

	Type            TransactionType `json:"type"`             // Receita ou despesa
	AmountCents     int64           `json:"amount_cents"`     // Valor total em centavos
	Description     string          `json:"description"`      // Descrição
	Notes           string          `json:"notes,omitempty"`  // Observações
	PaymentMethod   PaymentMethod   `json:"payment_method"`   // Forma de pagamento
	TransactionDate time.Time       `json:"transaction_date"` // Data da despesa/receita
	DueDate         time.Time       `json:"due_date"`         // Data de vencimento (1ª parcela, se parcelado)
	Paid            *time.Time      `json:"paid"`             // Data de pagamento

	// Recorrência
	IsRecurring   bool       `json:"is_recurring"`
	RecurrenceEnd *time.Time `json:"recurrence_end,omitempty"`
	// Série de recorrência: as ocorrências criadas juntas compartilham o mesmo recurrence_id; nulo sem recorrência
	RecurrenceID *uuid.UUID `json:"recurrence_id,omitempty"`

	// Parcelamento: 0 ou 1 significa pagamento único
	InstallmentCount int           `json:"installment_count,omitempty"`
	Installments     []Installment `json:"installments,omitempty"` // Parcelas geradas pelo servidor

	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`
}
