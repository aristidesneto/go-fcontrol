package services

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
)

// transactionListSpy registra a query recebida pelo store de lançamentos.
type transactionListSpy struct {
	transactionStore
	query repositories.TransactionQuery
}

func (s *transactionListSpy) ListTransactions(_ context.Context, q repositories.TransactionQuery) ([]models.Transaction, error) {
	s.query = q
	return nil, nil
}

func TestGetTransactionsPassesMonthToStore(t *testing.T) {
	store := &transactionListSpy{}
	svc := NewTransactionService(store, nil, nil)

	if _, err := svc.GetTransactions(context.Background(), TransactionFilter{UserID: uuid.New(), Month: "2027-01"}); err != nil {
		t.Fatalf("GetTransactions() error = %v", err)
	}
	if store.query.Month != "2027-01" {
		t.Fatalf("query.Month = %q, want 2027-01", store.query.Month)
	}
	wantStart := time.Date(2027, 1, 1, 0, 0, 0, 0, financeLocation)
	wantEnd := time.Date(2027, 2, 1, 0, 0, 0, 0, financeLocation)
	if !store.query.Start.Equal(wantStart) || !store.query.End.Equal(wantEnd) {
		t.Fatalf("query range = [%v, %v), want [%v, %v)", store.query.Start, store.query.End, wantStart, wantEnd)
	}
}

func TestMonthRange(t *testing.T) {
	// 2026-01-01 01:00 UTC ainda é 31/12/2025 em São Paulo (UTC-3).
	beforeBrazilNewYear := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	midDecember := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		month     string
		now       time.Time
		wantStart time.Time
		wantEnd   time.Time
		wantErr   bool
	}{
		{
			name:      "vazio usa o mês atual",
			month:     "",
			now:       midDecember,
			wantStart: time.Date(2026, 12, 1, 0, 0, 0, 0, financeLocation),
			wantEnd:   time.Date(2027, 1, 1, 0, 0, 0, 0, financeLocation),
		},
		{
			name:      "vazio respeita o fuso de São Paulo na virada do ano",
			month:     "",
			now:       beforeBrazilNewYear,
			wantStart: time.Date(2025, 12, 1, 0, 0, 0, 0, financeLocation),
			wantEnd:   time.Date(2026, 1, 1, 0, 0, 0, 0, financeLocation),
		},
		{
			name:      "mês informado",
			month:     "2026-02",
			now:       midDecember,
			wantStart: time.Date(2026, 2, 1, 0, 0, 0, 0, financeLocation),
			wantEnd:   time.Date(2026, 3, 1, 0, 0, 0, 0, financeLocation),
		},
		{name: "mês sem zero à esquerda", month: "2026-2", now: midDecember, wantErr: true},
		{name: "mês fora do intervalo", month: "2026-13", now: midDecember, wantErr: true},
		{name: "formato inválido", month: "12/2026", now: midDecember, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end, err := monthRange(tt.month, tt.now)
			if (err != nil) != tt.wantErr {
				t.Fatalf("monthRange(%q) err = %v, wantErr %v", tt.month, err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if !start.Equal(tt.wantStart) || !end.Equal(tt.wantEnd) {
				t.Fatalf("monthRange(%q) = [%v, %v), want [%v, %v)", tt.month, start, end, tt.wantStart, tt.wantEnd)
			}
		})
	}
}
