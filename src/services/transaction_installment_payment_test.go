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

// installmentPaymentStore registra as chamadas de pagamento e devolve o lançamento informado.
type installmentPaymentStore struct {
	transactionStore
	found       models.Transaction
	findErr     error
	installment *time.Time
	instCalls   int
}

func (s *installmentPaymentStore) FindTransactionByID(_ context.Context, _, _ uuid.UUID) (models.Transaction, error) {
	return s.found, s.findErr
}

func (s *installmentPaymentStore) SetInstallmentPaid(_ context.Context, _, _ uuid.UUID, _ int, paid *time.Time) error {
	s.instCalls++
	s.installment = paid
	return nil
}

// invoicePaymentCards é o cartão falso que registra a marcação de fatura.
type invoicePaymentCards struct {
	calls int
	card  uuid.UUID
	month string
}

func (c *invoicePaymentCards) FindByID(_ context.Context, id, _ uuid.UUID) (models.CreditCard, error) {
	return models.CreditCard{ID: id}, nil
}

func (c *invoicePaymentCards) SetInvoicePaid(_ context.Context, _, cardID uuid.UUID, month string, _ *time.Time) (int64, error) {
	c.calls++
	c.card = cardID
	c.month = month
	return 1, nil
}

func TestSetInstallmentPaidCardMarksWholeInvoice(t *testing.T) {
	card := uuid.New()
	paidAt := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	store := &installmentPaymentStore{found: models.Transaction{
		CreditCardID: &card,
		Installments: []models.Installment{
			{Number: 1, InvoiceMonth: "2027-01"},
			{Number: 2, InvoiceMonth: "2027-02"},
		},
	}}
	cards := &invoicePaymentCards{}
	svc := NewTransactionService(store, nil, cards)

	if _, err := svc.SetInstallmentPaid(context.Background(), uuid.New(), uuid.New().String(), 1, &paidAt); err != nil {
		t.Fatalf("SetInstallmentPaid() error = %v", err)
	}
	if cards.calls != 1 || store.instCalls != 0 {
		t.Fatalf("invoice calls = %d, installment calls = %d; want 1 and 0", cards.calls, store.instCalls)
	}
	if cards.card != card || cards.month != "2027-01" {
		t.Fatalf("SetInvoicePaid(card=%v, month=%q), want (%v, 2027-01)", cards.card, cards.month, card)
	}
}

func TestSetInstallmentPaidWithoutInstallmentReturnsNotFound(t *testing.T) {
	store := &installmentPaymentStore{found: models.Transaction{Installments: nil}}
	svc := NewTransactionService(store, nil, nil)

	_, err := svc.SetInstallmentPaid(context.Background(), uuid.New(), uuid.New().String(), 1, nil)
	if !errors.Is(err, ErrInstallmentNotFound) {
		t.Fatalf("error = %v, want ErrInstallmentNotFound", err)
	}
	if store.instCalls != 0 {
		t.Fatalf("store called for missing installment: installment=%d", store.instCalls)
	}
}

func TestSetInstallmentPaidMissingTransactionMapsNotFound(t *testing.T) {
	store := &installmentPaymentStore{findErr: repositories.ErrNotFound}
	svc := NewTransactionService(store, nil, nil)

	_, err := svc.SetInstallmentPaid(context.Background(), uuid.New(), uuid.New().String(), 1, nil)
	if !errors.Is(err, ErrTransactionNotFound) {
		t.Fatalf("error = %v, want ErrTransactionNotFound", err)
	}
}

func TestBuildScheduleKeepsImportedAmountOnlyWhileTotalUnchanged(t *testing.T) {
	previous := []models.Installment{
		{Number: 1, AmountCents: 340, Imported: true},
		{Number: 2, AmountCents: 300},
		{Number: 3, AmountCents: 360},
	}

	t.Run("same total keeps imported and rebalances open", func(t *testing.T) {
		got := buildSchedule(models.Transaction{AmountCents: 1000, InstallmentCount: 3}, nil, previous)
		requireInstallmentAmounts(t, got, []int64{340, 330, 330}, []bool{true, false, false})
	})

	t.Run("new total regenerates without imported amounts", func(t *testing.T) {
		got := buildSchedule(models.Transaction{AmountCents: 1200, InstallmentCount: 3}, nil, previous)
		requireInstallmentAmounts(t, got, []int64{400, 400, 400}, []bool{false, false, false})
	})
}

func TestBuildScheduleKeepsPaidDateByInstallmentNumber(t *testing.T) {
	paidAt := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	previous := []models.Installment{
		{Number: 1},
		{Number: 2, PaidDate: &paidAt},
		{Number: 3},
	}

	t.Run("grow keeps payment on same number", func(t *testing.T) {
		got := buildSchedule(models.Transaction{AmountCents: 4000, InstallmentCount: 4}, nil, previous)
		if len(got) != 4 {
			t.Fatalf("len = %d, want 4", len(got))
		}
		if got[1].PaidDate == nil || !got[1].PaidDate.Equal(paidAt) {
			t.Fatalf("installment 2 paid = %v, want %v", got[1].PaidDate, paidAt)
		}
		if got[0].PaidDate != nil || got[2].PaidDate != nil || got[3].PaidDate != nil {
			t.Fatalf("unexpected paid dates on other installments: %v %v %v", got[0].PaidDate, got[2].PaidDate, got[3].PaidDate)
		}
	})

	t.Run("shrink keeps payment on surviving number", func(t *testing.T) {
		got := buildSchedule(models.Transaction{AmountCents: 2000, InstallmentCount: 2}, nil, previous)
		if len(got) != 2 {
			t.Fatalf("len = %d, want 2", len(got))
		}
		if got[1].PaidDate == nil || !got[1].PaidDate.Equal(paidAt) {
			t.Fatalf("installment 2 paid = %v, want %v", got[1].PaidDate, paidAt)
		}
	})
}
