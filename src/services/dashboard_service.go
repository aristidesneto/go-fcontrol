package services

import (
	"context"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
	"strconv"
	"time"

	"github.com/google/uuid"
)

const (
	defaultDueDays          = 7
	maxDueDays              = 365
	dashboardMonths         = 12
	recentTransactionsLimit = 5
	dueItemsLimit           = 5
)

type DashboardFilter struct {
	UserID  uuid.UUID
	Month   string // YYYY-MM; vazio usa o mês atual
	DueDays string // inteiro entre 0 e maxDueDays; vazio usa defaultDueDays
}

// dashboardStore é o que o service precisa do repositório do dashboard.
type dashboardStore interface {
	MonthlySums(ctx context.Context, userID uuid.UUID, from, to string) ([]repositories.MonthlySum, error)
	DueSoon(ctx context.Context, userID uuid.UUID, from, to time.Time) (models.DashboardDueSoon, error)
	DueSoonItems(ctx context.Context, userID uuid.UUID, from, to time.Time, limit int) ([]models.DashboardDueItem, error)
	ExpensesByCategory(ctx context.Context, userID uuid.UUID, month string) ([]models.DashboardCategoryExpense, error)
	RecentTransactions(ctx context.Context, userID uuid.UUID, month string, limit int) ([]models.DashboardRecentTransaction, error)
}

type DashboardService struct {
	store dashboardStore
	now   func() time.Time
}

func NewDashboardService(store dashboardStore) *DashboardService {
	return &DashboardService{store: store, now: time.Now}
}

// GetSummary monta o resumo do mês. Totais usam a mesma regra de competência de GET /transaction.
func (s *DashboardService) GetSummary(ctx context.Context, f DashboardFilter) (models.DashboardSummary, error) {
	var fields []FieldError
	add := func(field, msg string) {
		fields = append(fields, FieldError{Field: field, Message: msg})
	}

	now := s.now()
	start, _, err := monthRange(f.Month, now)
	if err != nil {
		add("month", "month must be in format YYYY-MM")
	}

	days := defaultDueDays
	if f.DueDays != "" {
		days, err = strconv.Atoi(f.DueDays)
		if err != nil || days < 0 || days > maxDueDays {
			add("due_days", "due_days must be an integer between 0 and 365")
		}
	}

	if len(fields) > 0 {
		return models.DashboardSummary{}, &ValidationError{Fields: fields}
	}

	month := start.Format("2006-01")
	from := start.AddDate(0, -(dashboardMonths - 1), 0).Format("2006-01")

	sums, err := s.store.MonthlySums(ctx, f.UserID, from, month)
	if err != nil {
		return models.DashboardSummary{}, err
	}
	monthly := make([]models.DashboardMonth, dashboardMonths)
	index := make(map[string]int, dashboardMonths)
	for i := range monthly {
		monthly[i].Month = start.AddDate(0, i-(dashboardMonths-1), 0).Format("2006-01")
		index[monthly[i].Month] = i
	}
	for _, sum := range sums {
		i, ok := index[sum.Month]
		if !ok {
			continue
		}
		switch sum.Type {
		case models.IncomeTransaction:
			monthly[i].IncomeCents = sum.AmountCents
		case models.ExpenseTransaction:
			monthly[i].ExpenseCents = sum.AmountCents
		}
	}

	// "Hoje" e o vencimento são dias corridos em America/Sao_Paulo, a partir do relógio do servidor.
	today := now.In(financeLocation)
	year, mon, day := today.Date()
	dueFrom := time.Date(year, mon, day, 0, 0, 0, 0, financeLocation)
	dueTo := time.Date(year, mon, day+days+1, 0, 0, 0, 0, financeLocation)
	dueSoon, err := s.store.DueSoon(ctx, f.UserID, dueFrom, dueTo)
	if err != nil {
		return models.DashboardSummary{}, err
	}
	dueSoon.Days = days
	dueSoon.Items, err = s.store.DueSoonItems(ctx, f.UserID, dueFrom, dueTo, dueItemsLimit)
	if err != nil {
		return models.DashboardSummary{}, err
	}

	expenses, err := s.store.ExpensesByCategory(ctx, f.UserID, month)
	if err != nil {
		return models.DashboardSummary{}, err
	}
	recent, err := s.store.RecentTransactions(ctx, f.UserID, month, recentTransactionsLimit)
	if err != nil {
		return models.DashboardSummary{}, err
	}

	current := monthly[dashboardMonths-1]
	return models.DashboardSummary{
		Month: month,
		Totals: models.DashboardTotals{
			IncomeCents:  current.IncomeCents,
			ExpenseCents: current.ExpenseCents,
			BalanceCents: current.IncomeCents - current.ExpenseCents,
		},
		DueSoon:            dueSoon,
		Monthly:            monthly,
		ExpensesByCategory: expenses,
		RecentTransactions: recent,
	}, nil
}
