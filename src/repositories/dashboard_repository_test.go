package repositories

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go-fcontrol-api/src/models"

	"github.com/google/uuid"
)

// Requer TEST_DATABASE_URL (ver newTestUserRepo). Os fixtures usam meses de 2026-12 e 2027-01/02.
func TestDashboardRepositoryQueries(t *testing.T) {
	userRepo, pool := newTestUserRepo(t)
	ctx := context.Background()

	owner := newTestUser(t)
	other := newTestUser(t)
	for _, u := range []models.User{owner, other} {
		if err := userRepo.CreateUser(ctx, u); err != nil {
			t.Fatalf("CreateUser: %v", err)
		}
		id := u.ID.String()
		t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id) })
	}

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("fixture: %v", err)
		}
	}
	utc := func(y int, m time.Month, d, h int) time.Time {
		return time.Date(y, m, d, h, 0, 0, 0, time.UTC)
	}

	catExpense := uuid.New()
	catIncome := uuid.New()
	catOther := uuid.New()
	exec(`INSERT INTO categories (id, user_id, name, color, type) VALUES ($1, $2, 'Alimentação', '#22c55e', 'expense')`, catExpense, owner.ID.String())
	exec(`INSERT INTO categories (id, user_id, name, color, type) VALUES ($1, $2, 'Salário', '#0ea5e9', 'income')`, catIncome, owner.ID.String())
	exec(`INSERT INTO categories (id, user_id, name, color, type) VALUES ($1, $2, 'Outro', '#000000', 'expense')`, catOther, other.ID.String())

	insertTx := func(id uuid.UUID, user uuid.UUID, cat uuid.UUID, typ, desc string, amount int64, date time.Time, paid *time.Time, installments int) {
		t.Helper()
		exec(`INSERT INTO transactions (id, user_id, category_id, type, payment_method, amount_cents, description,
			transaction_date, installment_count, created_at)
			VALUES ($1, $2, $3, $4, 'cash', $5, $6, $7, GREATEST($8, 1), $7)`,
			id, user.String(), cat, typ, amount, desc, date, installments)
		if installments <= 1 {
			exec(`INSERT INTO installments (transaction_id, number, user_id, amount_cents, due_date, paid_date)
				VALUES ($1, 1, $2, $3, $4, $5)`, id, user.String(), amount, date, paid)
		}
	}

	// Compra à vista de 123,45 no dia 20/12, ainda não paga e vencendo no dia 20/12.
	mercado := uuid.New()
	insertTx(mercado, owner.ID, catExpense, "expense", "Mercado", 12345, utc(2026, 12, 20, 12), nil, 0)

	// Conta paga em 21/12, lançada em 22/12: conta no mês, mas não em "a vencer".
	paidDate := utc(2026, 12, 21, 12)
	luz := uuid.New()
	insertTx(luz, owner.ID, catExpense, "expense", "Conta de luz", 5000, utc(2026, 12, 22, 12), &paidDate, 0)

	salario := uuid.New()
	insertTx(salario, owner.ID, catIncome, "income", "Salário", 100000, utc(2026, 12, 5, 12), nil, 0)

	// Compra parcelada de 300,00 em 3x: a 1ª parcela cai na fatura de 2026-12, as demais em 2027.
	notebook := uuid.New()
	insertTx(notebook, owner.ID, catExpense, "expense", "Notebook", 30000, utc(2026, 12, 1, 12), nil, 3)
	for i, row := range []struct {
		due     time.Time
		invoice string
	}{
		{utc(2026, 12, 10, 12), "2026-12"},
		{utc(2027, 1, 10, 12), "2027-01"},
		{utc(2027, 2, 10, 12), "2027-02"},
	} {
		exec(`INSERT INTO installments (transaction_id, number, user_id, amount_cents, due_date, invoice_month)
			VALUES ($1, $2, $3, 10000, $4, $5)`, notebook, i+1, owner.ID.String(), row.due, row.invoice)
	}

	// Lançamento de outro usuário no mesmo mês: nunca deve aparecer nas consultas do dono.
	insertTx(uuid.New(), other.ID, catOther, "expense", "Alheio", 999999, utc(2026, 12, 15, 12), nil, 0)

	repo := NewDashboardRepository(pool)

	t.Run("somas mensais por competência", func(t *testing.T) {
		sums, err := repo.MonthlySums(ctx, owner.ID, "2026-12", "2027-01")
		if err != nil {
			t.Fatalf("MonthlySums: %v", err)
		}
		got := map[string]int64{}
		for _, s := range sums {
			got[s.Month+"/"+string(s.Type)] = s.AmountCents
		}
		// 2026-12: mercado 12345 + luz 5000 + 1ª parcela do notebook 10000 = 27345 de despesa.
		want := map[string]int64{
			"2026-12/expense": 27345,
			"2026-12/income":  100000,
			"2027-01/expense": 10000,
		}
		if len(got) != len(want) {
			t.Fatalf("sums = %v, esperado %v", got, want)
		}
		for k, v := range want {
			if got[k] != v {
				t.Fatalf("sums[%s] = %d, esperado %d (completo: %v)", k, got[k], v, got)
			}
		}
	})

	t.Run("a vencer ignora pagos e lançamentos fora do intervalo", func(t *testing.T) {
		due, err := repo.DueSoon(ctx, owner.ID, utc(2026, 12, 20, 0), utc(2026, 12, 28, 0))
		if err != nil {
			t.Fatalf("DueSoon: %v", err)
		}
		// Só o mercado: a luz está paga e a 1ª parcela vence em 10/12, antes da janela.
		if due.Count != 1 || due.AmountCents != 12345 {
			t.Fatalf("DueSoon = %+v, esperado count=1 amount=12345", due)
		}
	})

	t.Run("itens a vencer ordenados e limitados", func(t *testing.T) {
		// Janela própria em 2027-03, fora dos fixtures das outras consultas. Inseridos fora de ordem.
		for day := 6; day >= 1; day-- {
			insertTx(uuid.New(), owner.ID, catExpense, "expense", fmt.Sprintf("Venc %d", day), int64(100+day), utc(2027, 3, day, 12), nil, 0)
		}
		items, err := repo.DueSoonItems(ctx, owner.ID, utc(2027, 3, 1, 0), utc(2027, 3, 31, 0), 5)
		if err != nil {
			t.Fatalf("DueSoonItems: %v", err)
		}
		if len(items) != 5 {
			t.Fatalf("len(items) = %d, esperado 5 (limite)", len(items))
		}
		for i, it := range items {
			if want := fmt.Sprintf("Venc %d", i+1); it.Description != want {
				t.Fatalf("items[%d] = %q, esperado %q (ordem por vencimento)", i, it.Description, want)
			}
		}
		if items[0].AmountCents != 101 {
			t.Fatalf("items[0].AmountCents = %d, esperado 101", items[0].AmountCents)
		}
	})

	t.Run("despesas por categoria no mês", func(t *testing.T) {
		cats, err := repo.ExpensesByCategory(ctx, owner.ID, "2026-12")
		if err != nil {
			t.Fatalf("ExpensesByCategory: %v", err)
		}
		if len(cats) != 1 {
			t.Fatalf("ExpensesByCategory = %+v, esperado uma categoria", cats)
		}
		c := cats[0]
		if c.CategoryID != catExpense || c.Name != "Alimentação" || c.Color != "#22c55e" || c.AmountCents != 27345 {
			t.Fatalf("ExpensesByCategory[0] = %+v", c)
		}
	})

	t.Run("recentes trazem o total do lançamento", func(t *testing.T) {
		recent, err := repo.RecentTransactions(ctx, owner.ID, "2026-12", 10)
		if err != nil {
			t.Fatalf("RecentTransactions: %v", err)
		}
		// Ordem por data da compra desc. O notebook entra pela parcela de 2026-12, com o total de 30000.
		want := []struct {
			id     uuid.UUID
			amount int64
		}{{luz, 5000}, {mercado, 12345}, {salario, 100000}, {notebook, 30000}}
		if len(recent) != len(want) {
			t.Fatalf("RecentTransactions = %+v, esperado %d itens", recent, len(want))
		}
		for i, w := range want {
			if recent[i].ID != w.id || recent[i].AmountCents != w.amount {
				t.Fatalf("RecentTransactions[%d] = %+v, esperado id=%s amount=%d", i, recent[i], w.id, w.amount)
			}
		}
	})
}
