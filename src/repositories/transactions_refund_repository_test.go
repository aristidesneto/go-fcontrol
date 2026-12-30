package repositories

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"go-fcontrol-api/src/models"
)

// Requer TEST_DATABASE_URL com as migrations aplicadas (ver newTestUserRepo).
// Cobre o limite de estornos, a escrita atômica de um estorno rejeitado, a proteção de exclusão
// e a fatura do cartão com sinal: a compra fica na fatura de origem e o estorno subtrai na sua.
func TestRefundLimitAtomicityDeleteGuardAndSignedInvoice(t *testing.T) {
	userRepo, pool := newTestUserRepo(t)
	ctx := context.Background()

	owner := newTestUser(t)
	if err := userRepo.CreateUser(ctx, owner); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	userID := owner.ID
	t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID) })
	// Registrado depois do usuário: roda antes da remoção dele e libera a FK RESTRICT do cartão.
	t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM transactions WHERE user_id = $1`, userID) })

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("fixture: %v", err)
		}
	}
	day := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)

	cat := uuid.New()
	exec(`INSERT INTO categories (id, user_id, name, color, type) VALUES ($1, $2, 'Compras', '#22c55e', 'expense')`, cat, userID)
	card := uuid.New()
	exec(`INSERT INTO credit_cards (id, user_id, name, closing_day, due_day, created_at) VALUES ($1, $2, 'Visa', 10, 20, $3)`, card, userID, day)
	purchase := uuid.New()
	exec(`INSERT INTO transactions (id, user_id, category_id, credit_card_id, type, payment_method, amount_cents, description,
		transaction_date, installment_count, created_at)
		VALUES ($1, $2, $3, $4, 'expense', 'credit_card', 30000, 'Notebook', $5, 1, $5)`, purchase, userID, cat, card, day)
	exec(`INSERT INTO installments (transaction_id, number, user_id, amount_cents, due_date, invoice_month)
		VALUES ($1, 1, $2, 30000, $3, '2026-11')`, purchase, userID, day)

	refund := func(amount int64) models.Transaction {
		return models.Transaction{
			ID:               uuid.New(),
			UserID:           userID,
			CategoryID:       cat,
			CreditCardID:     &card,
			Type:             models.RefundTransaction,
			PaymentMethod:    "credit_card",
			AmountCents:      amount,
			Description:      "Estorno",
			TransactionDate:  day,
			InstallmentCount: 1,
			RefundOfID:       &purchase,
			CreatedAt:        day,
			Installments:     []models.Installment{{Number: 1, DueDate: day, AmountCents: amount, InvoiceMonth: "2026-12"}},
		}
	}

	repo := NewTransactionRepository(pool)
	if err := repo.CreateRefund(ctx, purchase, userID, refund(20000)); err != nil {
		t.Fatalf("CreateRefund 20000: %v", err)
	}
	if err := repo.CreateRefund(ctx, purchase, userID, refund(10001)); !errors.Is(err, ErrRefundExceedsAmount) {
		t.Fatalf("CreateRefund acima do valor: err = %v, want ErrRefundExceedsAmount", err)
	}
	var stored int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM transactions WHERE refund_of_id = $1`, purchase).Scan(&stored); err != nil {
		t.Fatalf("count refunds: %v", err)
	}
	if stored != 1 {
		t.Fatalf("estornos gravados = %d, want 1: estorno rejeitado não pode ser persistido", stored)
	}
	if err := repo.CreateRefund(ctx, purchase, userID, refund(10000)); err != nil {
		t.Fatalf("CreateRefund até o limite exato: %v", err)
	}

	got, err := repo.FindTransactionByID(ctx, purchase, userID)
	if err != nil {
		t.Fatalf("FindTransactionByID: %v", err)
	}
	if got.RefundedCents != 30000 {
		t.Fatalf("RefundedCents = %d, want 30000 (soma dos estornos gravados)", got.RefundedCents)
	}

	cc := NewCreditCardRepository(pool)
	nov, err := cc.CardSummaryTotals(ctx, userID, "2026-11", "2026-11")
	if err != nil {
		t.Fatalf("CardSummaryTotals 2026-11: %v", err)
	}
	if len(nov) != 1 || nov[0].InvoiceTotalCents != 30000 {
		t.Fatalf("fatura 2026-11 = %+v, want total 30000 (compra inalterada pelo estorno)", nov)
	}
	dec, err := cc.CardSummaryTotals(ctx, userID, "2026-12", "2026-12")
	if err != nil {
		t.Fatalf("CardSummaryTotals 2026-12: %v", err)
	}
	if len(dec) != 1 || dec[0].InvoiceTotalCents != -30000 {
		t.Fatalf("fatura 2026-12 = %+v, want total -30000 (estornos subtraem)", dec)
	}

	if err := repo.DeleteTransaction(ctx, purchase, userID); !errors.Is(err, ErrInUse) {
		t.Fatalf("DeleteTransaction com estornos: err = %v, want ErrInUse", err)
	}
}
