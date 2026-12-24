package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// CreditCard é um cartão de crédito do usuário. Lançamentos com payment_method credit_card referenciam um cartão.
type CreditCard struct {
	ID         bson.ObjectID `bson:"_id,omitempty" json:"id"`
	UserID     bson.ObjectID `bson:"user_id" json:"user_id"`
	Name       string        `bson:"name" json:"name"`
	ClosingDay int           `bson:"closing_day" json:"closing_day"` // Dia do fechamento da fatura (1-31)
	DueDay     int           `bson:"due_day" json:"due_day"`         // Dia do vencimento da fatura (1-31)
	LimitCents *int64        `bson:"limit_cents" json:"limit_cents"` // Limite em centavos; null quando não informado
	CreatedAt  time.Time     `bson:"created_at" json:"created_at"`
	UpdatedAt  *time.Time    `bson:"updated_at,omitempty" json:"updated_at,omitempty"`
}

// CreditCardInput é o payload de criação e substituição. Não inclui campos gerados pelo servidor.
type CreditCardInput struct {
	UserID     bson.ObjectID `json:"user_id"`
	Name       string        `json:"name"`
	ClosingDay int           `json:"closing_day"`
	DueDay     int           `json:"due_day"`
	LimitCents *int64        `json:"limit_cents"`
}
