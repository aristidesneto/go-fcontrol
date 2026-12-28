package repositories

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"go-fcontrol-api/src/models"
)

// Requer TEST_DATABASE_URL com as migrations aplicadas (ver newTestUserRepo).
func TestSetInstallmentPaidAndInvoicePaid(t *testing.T) {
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
	// Registrado depois dos usuários: roda antes da remoção deles e libera a FK RESTRICT do cartão.
	t.Cleanup(func() {
		pool.Exec(ctx, `DELETE FROM transactions WHERE user_id = ANY($1::uuid[])`, []string{owner.ID.String(), other.ID.String()})
	})

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("fixture: %v", err)
		}
	}
	due := time.Date(2027, 1, 20, 12, 0, 0, 0, time.UTC)

	cat := uuid.New()
	exec(`INSERT INTO categories (id, user_id, name, color, type) VALUES ($1, $2, 'Compras', '#22c55e', 'expense')`, cat, owner.ID.String())
	catOther := uuid.New()
	exec(`INSERT INTO categories (id, user_id, name, color, type) VALUES ($1, $2, 'Outro', '#000000', 'expense')`, catOther, other.ID.String())

	card := uuid.New()
	exec(`INSERT INTO credit_cards (id, user_id, name, closing_day, due_day, created_at) VALUES ($1, $2, 'Visa', 10, 20, $3)`, card, owner.ID.String(), due)
	otherCard := uuid.New()
	exec(`INSERT INTO credit_cards (id, user_id, name, closing_day, due_day, created_at) VALUES ($1, $2, 'Outro', 10, 20, $3)`, otherCard, other.ID.String(), due)

	// insertCardTx cria um lançamento no cartão com uma parcela por invoice (número = índice + 1).
	insertCardTx := func(user, cardID, categoryID uuid.UUID, desc string, invoices ...string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		exec(`INSERT INTO transactions (id, user_id, category_id, credit_card_id, type, payment_method, amount_cents, description,
			transaction_date, installment_count, created_at)
			VALUES ($1, $2, $3, $4, 'expense', 'credit_card', 20000, $5, $6, GREATEST($7, 1), $6)`,
			id, user.String(), categoryID, cardID, desc, due, len(invoices))
		for i, inv := range invoices {
			exec(`INSERT INTO installments (transaction_id, number, user_id, amount_cents, due_date, invoice_month)
				VALUES ($1, $2, $3, 10000, $4, $5)`, id, i+1, user.String(), due, inv)
		}
		return id
	}

	notebook := insertCardTx(owner.ID, card, cat, "Notebook", "2027-01", "2027-02")
	mercado := insertCardTx(owner.ID, card, cat, "Mercado", "2027-01", "2027-02")
	alheio := insertCardTx(other.ID, otherCard, catOther, "Alheio", "2027-01")

	paidOf := func(tx uuid.UUID, number int) bool {
		t.Helper()
		var p *time.Time
		if err := pool.QueryRow(ctx, `SELECT paid_date FROM installments WHERE transaction_id = $1 AND number = $2`, tx, number).Scan(&p); err != nil {
			t.Fatalf("read paid_date: %v", err)
		}
		return p != nil
	}

	repo := NewTransactionRepository(pool)
	cardRepo := NewCreditCardRepository(pool)
	paid := time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC)

	t.Run("fatura marca parcelas da mesma fatura em todos os lançamentos do cartão", func(t *testing.T) {
		if _, err := cardRepo.SetInvoicePaid(ctx, owner.ID, card, "2027-01", &paid); err != nil {
			t.Fatalf("SetInvoicePaid: %v", err)
		}
		if !paidOf(notebook, 1) || !paidOf(mercado, 1) {
			t.Fatalf("parcelas da fatura 2027-01 não foram marcadas")
		}
		if paidOf(notebook, 2) || paidOf(mercado, 2) {
			t.Fatalf("parcelas da fatura 2027-02 foram marcadas indevidamente")
		}
		if paidOf(alheio, 1) {
			t.Fatalf("parcela de outro usuário/cartão foi marcada")
		}
	})

	t.Run("fatura com paid nulo desfaz o pagamento", func(t *testing.T) {
		if _, err := cardRepo.SetInvoicePaid(ctx, owner.ID, card, "2027-01", nil); err != nil {
			t.Fatalf("SetInvoicePaid(nil): %v", err)
		}
		if paidOf(notebook, 1) || paidOf(mercado, 1) {
			t.Fatalf("pagamento da fatura 2027-01 não foi desfeito")
		}
	})

	t.Run("parcela individual marca só a parcela do dono", func(t *testing.T) {
		if err := repo.SetInstallmentPaid(ctx, notebook, owner.ID, 2, &paid); err != nil {
			t.Fatalf("SetInstallmentPaid: %v", err)
		}
		if !paidOf(notebook, 2) || paidOf(notebook, 1) || paidOf(mercado, 2) {
			t.Fatalf("SetInstallmentPaid alterou parcelas erradas")
		}
	})

	t.Run("resposta do lançamento deriva vencimento e fatura da parcela 1", func(t *testing.T) {
		got, err := repo.FindTransactionByID(ctx, notebook, owner.ID)
		if err != nil {
			t.Fatalf("FindTransactionByID: %v", err)
		}
		if got.InstallmentCount != 2 || got.InvoiceMonth != "2027-01" || !got.DueDate.Equal(due) {
			t.Fatalf("transaction fields = count %d, invoice %q, due %v; want 2, 2027-01, %v", got.InstallmentCount, got.InvoiceMonth, got.DueDate, due)
		}
	})

	t.Run("FK rejeita parcela com dono diferente do lançamento", func(t *testing.T) {
		_, err := pool.Exec(ctx, `INSERT INTO installments (transaction_id, number, user_id, amount_cents, due_date)
			VALUES ($1, 99, $2, 1, $3)`, notebook, other.ID.String(), due)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
			t.Fatalf("erro de FK = %v, want SQLSTATE 23503", err)
		}
	})

	t.Run("usuário diferente ou parcela inexistente retorna ErrNotFound", func(t *testing.T) {
		if err := repo.SetInstallmentPaid(ctx, notebook, other.ID, 1, &paid); !errors.Is(err, ErrNotFound) {
			t.Fatalf("outro usuário: err = %v, want ErrNotFound", err)
		}
		if err := repo.SetInstallmentPaid(ctx, notebook, owner.ID, 9, &paid); !errors.Is(err, ErrNotFound) {
			t.Fatalf("parcela inexistente: err = %v, want ErrNotFound", err)
		}
		if paidOf(notebook, 1) {
			t.Fatalf("parcela de outro usuário foi alterada")
		}
	})
}
