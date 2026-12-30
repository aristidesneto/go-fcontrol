package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
)

// originSpy devolve a compra informada pelo id e pelo dono, como o repositório faria.
type originSpy struct {
	transactionStore
	original models.Transaction
}

func (s *originSpy) FindTransactionByID(_ context.Context, id, userID uuid.UUID) (models.Transaction, error) {
	if id != s.original.ID || userID != s.original.UserID {
		return models.Transaction{}, repositories.ErrNotFound
	}
	return s.original, nil
}

// validationField devolve o campo do único erro de validação, ou "" se o erro não for ValidationError.
func validationField(err error) string {
	var ve *ValidationError
	if errors.As(err, &ve) && len(ve.Fields) == 1 {
		return ve.Fields[0].Field
	}
	return ""
}

func TestRefundTransactionRejectsNonRefundableOriginals(t *testing.T) {
	user := uuid.New()
	base := models.Transaction{ID: uuid.New(), UserID: user, Type: models.ExpenseTransaction, AmountCents: 10000}

	tests := []struct {
		name      string
		mutate    func(*models.Transaction)
		wantField string
	}{
		{"receita não estorna", func(o *models.Transaction) { o.Type = models.IncomeTransaction }, "type"},
		{"estorno não estorna de novo", func(o *models.Transaction) {
			orig := uuid.New()
			o.Type = models.RefundTransaction
			o.RefundOfID = &orig
		}, "type"},
		{"recorrente não estorna", func(o *models.Transaction) { o.IsRecurring = true }, "is_recurring"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orig := base
			tt.mutate(&orig)
			svc := NewTransactionService(&originSpy{original: orig}, nil, nil)

			in := models.RefundInput{AmountCents: 100, TransactionDate: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
			_, err := svc.RefundTransaction(context.Background(), user, orig.ID.String(), in)
			if got := validationField(err); got != tt.wantField {
				t.Fatalf("RefundTransaction err = %v, campo %q; want campo %q", err, got, tt.wantField)
			}
		})
	}
}

func TestUpdateTransactionBlocksRefundsAndTypeChange(t *testing.T) {
	user := uuid.New()
	purchase := uuid.New()

	tests := []struct {
		name      string
		existing  models.Transaction
		in        models.TransactionInput
		wantField string
	}{
		{
			name:      "não troca tipo de despesa para receita",
			existing:  models.Transaction{ID: uuid.New(), UserID: user, Type: models.ExpenseTransaction},
			in:        models.TransactionInput{Type: models.IncomeTransaction},
			wantField: "type",
		},
		{
			name:      "não altera valor de despesa com estorno",
			existing:  models.Transaction{ID: uuid.New(), UserID: user, Type: models.ExpenseTransaction, AmountCents: 20000, RefundedCents: 20000},
			in:        models.TransactionInput{Type: models.ExpenseTransaction, AmountCents: 35000},
			wantField: "amount_cents",
		},
		{
			name:      "estorno não é editável",
			existing:  models.Transaction{ID: uuid.New(), UserID: user, Type: models.RefundTransaction, RefundOfID: &purchase},
			in:        models.TransactionInput{Type: models.RefundTransaction},
			wantField: "id",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewTransactionService(&originSpy{original: tt.existing}, nil, nil)
			_, err := svc.UpdateTransaction(context.Background(), user, tt.existing.ID.String(), tt.in)
			if got := validationField(err); got != tt.wantField {
				t.Fatalf("UpdateTransaction err = %v, campo %q; want campo %q", err, got, tt.wantField)
			}
		})
	}
}
