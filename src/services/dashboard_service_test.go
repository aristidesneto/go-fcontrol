package services

import (
	"context"
	"errors"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeDashboardStore struct {
	sums    []repositories.MonthlySum
	dueSoon models.DashboardDueSoon
	items   []models.DashboardDueItem
	dueFrom time.Time
	dueTo   time.Time
}

func (f *fakeDashboardStore) MonthlySums(_ context.Context, _ uuid.UUID, _, _ string) ([]repositories.MonthlySum, error) {
	return f.sums, nil
}

func (f *fakeDashboardStore) DueSoon(_ context.Context, _ uuid.UUID, from, to time.Time) (models.DashboardDueSoon, error) {
	f.dueFrom, f.dueTo = from, to
	return f.dueSoon, nil
}

func (f *fakeDashboardStore) DueSoonItems(_ context.Context, _ uuid.UUID, _, _ time.Time, limit int) ([]models.DashboardDueItem, error) {
	if len(f.items) > limit {
		return f.items[:limit], nil
	}
	return f.items, nil
}

func (f *fakeDashboardStore) ExpensesByCategory(context.Context, uuid.UUID, string) ([]models.DashboardCategoryExpense, error) {
	return nil, nil
}

func (f *fakeDashboardStore) RecentTransactions(context.Context, uuid.UUID, string, int) ([]models.DashboardRecentTransaction, error) {
	return nil, nil
}

func newTestDashboardService(store dashboardStore, now time.Time) *DashboardService {
	s := NewDashboardService(store)
	s.now = func() time.Time { return now }
	return s
}

func TestDashboardServiceRejectsInvalidFilters(t *testing.T) {
	now := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		month   string
		dueDays string
		field   string
	}{
		{name: "mês fora do intervalo", month: "2026-13", field: "month"},
		{name: "mês sem zero à esquerda", month: "2026-1", field: "month"},
		{name: "due_days não numérico", dueDays: "abc", field: "due_days"},
		{name: "due_days negativo", dueDays: "-1", field: "due_days"},
		{name: "due_days acima de 365", dueDays: "366", field: "due_days"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestDashboardService(&fakeDashboardStore{}, now)
			_, err := s.GetSummary(context.Background(), DashboardFilter{UserID: uuid.New(), Month: tt.month, DueDays: tt.dueDays})
			var vErr *ValidationError
			if !errors.As(err, &vErr) {
				t.Fatalf("err = %v, esperado ValidationError", err)
			}
			if len(vErr.Fields) != 1 || vErr.Fields[0].Field != tt.field {
				t.Fatalf("fields = %+v, esperado apenas %q", vErr.Fields, tt.field)
			}
		})
	}
}

func TestDashboardServiceSummary(t *testing.T) {
	// 2026-12-27 01:00 UTC ainda é 2026-12-26 em America/Sao_Paulo: "hoje" segue o fuso do negócio.
	now := time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC)
	store := &fakeDashboardStore{
		sums: []repositories.MonthlySum{
			{Month: "2026-12", Type: models.IncomeTransaction, AmountCents: 500000},
			{Month: "2026-12", Type: models.ExpenseTransaction, AmountCents: 120000},
			{Month: "2026-11", Type: models.ExpenseTransaction, AmountCents: 80000},
			{Month: "2025-06", Type: models.IncomeTransaction, AmountCents: 999},
		},
		dueSoon: models.DashboardDueSoon{Count: 2, AmountCents: 12433},
		items: []models.DashboardDueItem{
			{ID: uuid.Nil, Description: "Mercado", AmountCents: 12345},
			{ID: uuid.Nil, Description: "Internet", AmountCents: 88},
			{ID: uuid.Nil, Description: "Água", AmountCents: 1},
		},
	}
	s := newTestDashboardService(store, now)

	got, err := s.GetSummary(context.Background(), DashboardFilter{UserID: uuid.New()})
	if err != nil {
		t.Fatalf("GetSummary: %v", err)
	}
	if got.Month != "2026-12" {
		t.Fatalf("Month = %q, esperado 2026-12 (mês atual no fuso do negócio)", got.Month)
	}
	if want := (models.DashboardTotals{IncomeCents: 500000, ExpenseCents: 120000, BalanceCents: 380000}); got.Totals != want {
		t.Fatalf("Totals = %+v, esperado %+v", got.Totals, want)
	}
	if len(got.Monthly) != 12 || got.Monthly[0].Month != "2026-01" || got.Monthly[11].Month != "2026-12" {
		t.Fatalf("Monthly deve cobrir 2026-01..2026-12, veio %+v", got.Monthly)
	}
	if want := (models.DashboardMonth{Month: "2026-11", ExpenseCents: 80000}); got.Monthly[10] != want {
		t.Fatalf("Monthly[2026-11] = %+v, esperado %+v (meses sem lançamento devem vir zerados)", got.Monthly[10], want)
	}
	for _, m := range got.Monthly {
		if m.Month == "2025-06" {
			t.Fatalf("mês fora da janela de 12 meses não deve aparecer: %+v", m)
		}
	}
	if got.DueSoon.Days != 7 || got.DueSoon.Count != 2 || got.DueSoon.AmountCents != 12433 {
		t.Fatalf("DueSoon = %+v", got.DueSoon)
	}
	if len(got.DueSoon.Items) != 3 || got.DueSoon.Items[0].Description != "Mercado" {
		t.Fatalf("DueSoon.Items = %+v, esperado os itens do store na ordem recebida", got.DueSoon.Items)
	}
	// Janela [hoje, hoje+7] em America/Sao_Paulo: hoje é 2026-12-26, o limite superior é exclusivo.
	if want := time.Date(2026, 12, 26, 0, 0, 0, 0, financeLocation); !store.dueFrom.Equal(want) {
		t.Fatalf("dueFrom = %v, esperado %v", store.dueFrom, want)
	}
	if want := time.Date(2027, 1, 3, 0, 0, 0, 0, financeLocation); !store.dueTo.Equal(want) {
		t.Fatalf("dueTo = %v, esperado %v", store.dueTo, want)
	}
}

func TestDashboardServiceDueItemsLimit(t *testing.T) {
	now := time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC)
	store := &fakeDashboardStore{}
	for i := range 8 {
		store.items = append(store.items, models.DashboardDueItem{Description: "x", AmountCents: int64(i + 1)})
	}
	s := newTestDashboardService(store, now)

	got, err := s.GetSummary(context.Background(), DashboardFilter{UserID: uuid.New()})
	if err != nil {
		t.Fatalf("GetSummary: %v", err)
	}
	if len(got.DueSoon.Items) != dueItemsLimit {
		t.Fatalf("len(Items) = %d, esperado limite de %d", len(got.DueSoon.Items), dueItemsLimit)
	}
}

func TestDashboardServiceDueWindow(t *testing.T) {
	now := time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC) // 2026-12-26 em America/Sao_Paulo
	tests := []struct {
		name     string
		dueDays  string
		wantDays int
		wantTo   time.Time
	}{
		{name: "padrão de 7 dias", dueDays: "", wantDays: 7, wantTo: time.Date(2027, 1, 3, 0, 0, 0, 0, financeLocation)},
		{name: "0 dias cobre só hoje", dueDays: "0", wantDays: 0, wantTo: time.Date(2026, 12, 27, 0, 0, 0, 0, financeLocation)},
		{name: "30 dias", dueDays: "30", wantDays: 30, wantTo: time.Date(2027, 1, 26, 0, 0, 0, 0, financeLocation)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeDashboardStore{}
			s := newTestDashboardService(store, now)
			got, err := s.GetSummary(context.Background(), DashboardFilter{UserID: uuid.New(), DueDays: tt.dueDays})
			if err != nil {
				t.Fatalf("GetSummary: %v", err)
			}
			if !store.dueTo.Equal(tt.wantTo) {
				t.Fatalf("dueTo = %v, esperado %v", store.dueTo, tt.wantTo)
			}
			if store.dueFrom.Format("2006-01-02") != "2026-12-26" {
				t.Fatalf("dueFrom = %v, esperado 2026-12-26", store.dueFrom)
			}
			if got.DueSoon.Days != tt.wantDays {
				t.Fatalf("DueSoon.Days = %d, esperado %d", got.DueSoon.Days, tt.wantDays)
			}
		})
	}
}
