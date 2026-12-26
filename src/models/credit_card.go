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
	ClosingDay int       `json:"closing_day"`
	DueDay     int       `json:"due_day"`
	LimitCents *int64    `json:"limit_cents"`
}
