package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"go-fcontrol-api/src/models"
)

// recurrenceStore registra o que o service grava e remove numa série.
type recurrenceStore struct {
	transactionStore
	created       []models.Transaction
	found         models.Transaction
	deletedSeries uuid.UUID
	deletedFrom   *time.Time
}

func (s *recurrenceStore) CreateTransactions(_ context.Context, ts []models.Transaction) error {
	s.created = ts
	return nil
}

func (s *recurrenceStore) FindTransactionByID(_ context.Context, _, _ uuid.UUID) (models.Transaction, error) {
	return s.found, nil
}

func (s *recurrenceStore) DeleteRecurrence(_ context.Context, recurrenceID, _ uuid.UUID, from *time.Time) error {
	s.deletedSeries = recurrenceID
	s.deletedFrom = from
	return nil
}

// expenseCategories aceita qualquer categoria de despesa do usuário.
type expenseCategories struct{}

func (expenseCategories) FindByIDAndUser(_ context.Context, _, _ uuid.UUID) (models.Category, error) {
	return models.Category{Type: string(models.ExpenseTransaction)}, nil
}

func TestRecurrenceDatesCapsAt60Occurrences(t *testing.T) {
	start := time.Date(2027, 1, 31, 12, 0, 0, 0, time.UTC)
	dates := recurrenceDates(start, nil)

	if len(dates) != maxRecurrenceOccurrences {
		t.Fatalf("len(dates) = %d, want %d", len(dates), maxRecurrenceOccurrences)
	}
	if want := time.Date(2027, 2, 28, 12, 0, 0, 0, time.UTC); !dates[1].Equal(want) {
		t.Fatalf("dates[1] = %v, want %v", dates[1], want)
	}
	if want := time.Date(2031, 12, 31, 12, 0, 0, 0, time.UTC); !dates[59].Equal(want) {
		t.Fatalf("dates[59] = %v, want %v", dates[59], want)
	}
}

func TestRecurrenceDatesStopsAtRecurrenceEnd(t *testing.T) {
	start := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	end := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)
	if dates := recurrenceDates(start, &end); len(dates) != 3 {
		t.Fatalf("len(dates) = %d, want 3", len(dates))
	}
}

func TestCreateRecurringTransactionSharesSeries(t *testing.T) {
	store := &recurrenceStore{}
	svc := NewTransactionService(store, expenseCategories{}, nil)

	start := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	end := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)
	first, err := svc.CreateTransaction(context.Background(), uuid.New(), models.TransactionInput{
		CategoryID:      uuid.New(),
		Type:            models.ExpenseTransaction,
		AmountCents:     1000,
		Description:     "Aluguel",
		PaymentMethod:   models.PixPayment,
		TransactionDate: start,
		DueDate:         start,
		IsRecurring:     true,
		RecurrenceEnd:   &end,
	})
	if err != nil {
		t.Fatalf("CreateTransaction() error = %v", err)
	}

	if len(store.created) != 3 {
		t.Fatalf("created = %d occurrences, want 3", len(store.created))
	}
	if first.ID != store.created[0].ID {
		t.Fatalf("returned ID = %v, want first occurrence %v", first.ID, store.created[0].ID)
	}
	series := store.created[0].RecurrenceID
	if series == nil {
		t.Fatal("first occurrence has no recurrence_id")
	}
	ids := make(map[uuid.UUID]bool, len(store.created))
	for i, occ := range store.created {
		if occ.RecurrenceID == nil || *occ.RecurrenceID != *series {
			t.Fatalf("occurrence %d recurrence_id = %v, want %v", i, occ.RecurrenceID, *series)
		}
		if ids[occ.ID] {
			t.Fatalf("occurrence %d reuses id %v", i, occ.ID)
		}
		ids[occ.ID] = true
		if occ.InstallmentCount != 1 {
			t.Fatalf("occurrence %d installment_count = %d, want 1", i, occ.InstallmentCount)
		}
		if len(occ.Installments) != 1 || occ.Installments[0].PaidDate != nil {
			t.Fatalf("occurrence %d installments = %+v, want one unpaid installment", i, occ.Installments)
		}
	}
	if want := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC); !store.created[2].TransactionDate.Equal(want) {
		t.Fatalf("last transaction_date = %v, want %v", store.created[2].TransactionDate, want)
	}
}

func TestDeleteFutureRecurrenceFromTransactionDate(t *testing.T) {
	seriesID := uuid.New()
	feb := time.Date(2027, 2, 10, 12, 0, 0, 0, time.UTC)
	store := &recurrenceStore{found: models.Transaction{ID: uuid.New(), RecurrenceID: &seriesID, TransactionDate: feb}}
	svc := NewTransactionService(store, nil, nil)

	if err := svc.DeleteTransaction(context.Background(), uuid.New(), store.found.ID.String(), DeleteFuture); err != nil {
		t.Fatalf("DeleteTransaction(future) error = %v", err)
	}
	if store.deletedSeries != seriesID {
		t.Fatalf("deleted series = %v, want %v", store.deletedSeries, seriesID)
	}
	if store.deletedFrom == nil || !store.deletedFrom.Equal(feb) {
		t.Fatalf("deleted from = %v, want %v", store.deletedFrom, feb)
	}

	if err := svc.DeleteTransaction(context.Background(), uuid.New(), store.found.ID.String(), DeleteAll); err != nil {
		t.Fatalf("DeleteTransaction(all) error = %v", err)
	}
	if store.deletedFrom != nil {
		t.Fatalf("scope all deleted from = %v, want nil", store.deletedFrom)
	}
}

func TestDeleteRecurrenceScopeRequiresRecurringTransaction(t *testing.T) {
	store := &recurrenceStore{found: models.Transaction{ID: uuid.New()}}
	svc := NewTransactionService(store, nil, nil)

	err := svc.DeleteTransaction(context.Background(), uuid.New(), store.found.ID.String(), DeleteAll)
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("DeleteTransaction(all) on non-recurring error = %v, want ValidationError", err)
	}
}
