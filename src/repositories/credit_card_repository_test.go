package repositories

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Requer TEST_DATABASE_URL com as migrations aplicadas (ver newTestUserRepo).
// Regra do limite: conta parcelas não pagas de faturas a partir do mês atual; parcela passada não paga e parcela futura paga ficam fora.
func TestCardSummaryTotalsOpenLimitRule(t *testing.T) {
	userRepo, pool := newTestUserRepo(t)
	ctx := context.Background()

	owner := newTestUser(t)
	if err := userRepo.CreateUser(ctx, owner); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	userID := owner.ID.String()
	t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID) })
	// Registrado depois do usuário: roda antes da remoção dele e libera a FK RESTRICT do cartão.
	t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM transactions WHERE user_id = $1`, userID) })

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("fixture: %v", err)
		}
	}
	day := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	paidAt := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	cat := uuid.New()
	exec(`INSERT INTO categories (id, user_id, name, color, type) VALUES ($1, $2, 'Compras', '#22c55e', 'expense')`, cat, userID)
	card := uuid.New()
	exec(`INSERT INTO credit_cards (id, user_id, name, closing_day, due_day, created_at) VALUES ($1, $2, 'Visa', 10, 20, $3)`, card, userID, day)
	tx := uuid.New()
	exec(`INSERT INTO transactions (id, user_id, category_id, credit_card_id, type, payment_method, amount_cents, description,
		transaction_date, installment_count, created_at)
		VALUES ($1, $2, $3, $4, 'expense', 'credit_card', 40000, 'Notebook', $5, 4, $5)`,
		tx, userID, cat, card, day)

	installment := func(number int, invoice string, paid *time.Time) {
		t.Helper()
		exec(`INSERT INTO installments (transaction_id, number, user_id, amount_cents, due_date, invoice_month, paid_date)
			VALUES ($1, $2, $3, 10000, $4, $5, $6)`, tx, number, userID, day, invoice, paid)
	}
	installment(1, "2026-11", nil)     // passada não paga: fora do limite
	installment(2, "2026-12", nil)     // mês atual não paga: dentro do limite
	installment(3, "2027-01", &paidAt) // futura paga: fora do limite
	installment(4, "2027-02", nil)     // futura não paga: dentro do limite

	repo := NewCreditCardRepository(pool)
	totals, err := repo.CardSummaryTotals(ctx, owner.ID, "2026-12", "2026-12")
	if err != nil {
		t.Fatalf("CardSummaryTotals: %v", err)
	}
	if len(totals) != 1 || totals[0].CreditCardID != card {
		t.Fatalf("CardSummaryTotals = %+v, want one row for card %v", totals, card)
	}
	got := totals[0]
	if got.OpenCents != 20000 {
		t.Fatalf("OpenCents = %d, want 20000 (parcelas 2026-12 e 2027-02 não pagas)", got.OpenCents)
	}
	if got.InvoiceTotalCents != 10000 || got.InvoicePaidCents != 0 || got.InstallmentsCount != 1 {
		t.Fatalf("fatura 2026-12 = total %d, paga %d, parcelas %d; want 10000, 0, 1",
			got.InvoiceTotalCents, got.InvoicePaidCents, got.InstallmentsCount)
	}
}
