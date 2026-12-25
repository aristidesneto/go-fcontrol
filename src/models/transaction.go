package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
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

// type RecurrenceType string

// const (
// 	NoneRecurrence    RecurrenceType = "none"    // Lançamento único
// 	MonthlyRecurrence RecurrenceType = "monthly" // Fixa mensal
// 	WeeklyRecurrence  RecurrenceType = "weekly"  // Ex: assinatura semanal
// 	YearlyRecurrence  RecurrenceType = "yearly"  // Ex: seguro anual
// )

type Installment struct {
	Number       int        `form:"number" bson:"number" json:"number"`                                          // Nº da parcela (1, 2, 3...)
	DueDate      time.Time  `form:"due_date" bson:"due_date" json:"due_date"`                                    // Data de vencimento
	Amount       float64    `form:"amount" bson:"amount" json:"amount"`                                          // Valor da parcela
	PaidDate     *time.Time `form:"paid_date" bson:"paid_date,omitempty" json:"paid_date,omitempty"`             // Data em que foi paga (se houver)
	InvoiceMonth string     `form:"invoice_month" bson:"invoice_month,omitempty" json:"invoice_month,omitempty"` // Fatura (YYYY-MM) da parcela; só com cartão
}

type Transaction struct {
	ID         bson.ObjectID `form:"id" bson:"_id,omitempty" json:"id"`
	UserId     bson.ObjectID `form:"user_id" bson:"user_id" json:"user_id"`
	CategoryID bson.ObjectID `form:"category_id" bson:"category_id" json:"category_id"`
	// Cartão usado quando payment_method é credit_card
	CreditCardID bson.ObjectID `form:"credit_card_id" bson:"credit_card_id,omitempty" json:"credit_card_id,omitempty"`
	// Mês de vencimento da fatura (YYYY-MM) do lançamento com cartão; opcional, sem ele é calculado pela data da compra
	InvoiceMonth string `form:"invoice_month" bson:"invoice_month,omitempty" json:"invoice_month,omitempty"`

	Type            TransactionType `form:"type" bson:"type" json:"type"`                                     // Receita ou despesa
	Amount          float64         `form:"amount" bson:"amount" json:"amount"`                               // Valor total
	Description     string          `form:"description" bson:"description" json:"description"`                // Descrição
	Notes           string          `form:"notes" bson:"notes,omitempty" json:"notes,omitempty"`              // Observações
	PaymentMethod   PaymentMethod   `form:"payment_method" bson:"payment_method" json:"payment_method"`       // Forma de pagamento
	TransactionDate time.Time       `form:"transaction_date" bson:"transaction_date" json:"transaction_date"` // Data da despesa/receita
	DueDate         time.Time       `form:"due_date" bson:"due_date" json:"due_date"`                         // Data de vencimento (1ª parcela, se parcelado)
	Paid            *time.Time      `form:"paid" bson:"paid" json:"paid"`                                     // Data de pagamento

	// Recorrência
	IsRecurring   bool       `form:"is_recurring" bson:"is_recurring" json:"is_recurring"`                           // Lançamento recorrente
	RecurrenceEnd *time.Time `form:"recurrence_end" bson:"recurrence_end,omitempty" json:"recurrence_end,omitempty"` // Data fim da recorrência

	// Parcelamento: 0 ou 1 significa pagamento único
	InstallmentCount int           `form:"installment_count" bson:"installment_count,omitempty" json:"installment_count,omitempty"` // total de parcelas
	Installments     []Installment `form:"installments" bson:"installments,omitempty" json:"installments,omitempty"`                // Parcelas geradas pelo servidor

	// Metadata
	CreatedAt time.Time  `form:"created_at" bson:"created_at" json:"created_at"`
	UpdatedAt *time.Time `form:"updated_at" bson:"updated_at" json:"updated_at"`
}
