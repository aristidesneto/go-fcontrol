package services

import (
	"context"
	"os"
	"strings"
	"testing"

	"go-fcontrol-api/src/repositories"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestCreditCardImportPostgres(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL não definido")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	userID, cardID, categoryID := uuid.New(), uuid.New(), uuid.New()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (id, name, email, password_hash, created_at) VALUES ($1, 'Importação', $2, 'hash', now())`, userID, userID.String()+"@example.com")
	t.Cleanup(func() {
		if _, err := pool.Exec(ctx, `DELETE FROM transactions WHERE user_id = $1`, userID); err != nil {
			t.Errorf("limpeza de lançamentos: %v", err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID); err != nil {
			t.Errorf("limpeza de usuário: %v", err)
		}
	})
	exec(`INSERT INTO categories (id, user_id, name, color, type) VALUES ($1, $2, 'Importação', '#000000', 'expense')`, categoryID, userID)
	exec(`INSERT INTO credit_cards (id, user_id, name, closing_day, due_day, created_at) VALUES ($1, $2, 'Teste', 10, 20, now())`, cardID, userID)

	service := NewTransactionService(repositories.NewTransactionRepository(pool), repositories.NewCategoryRepository(pool), repositories.NewCreditCardRepository(pool))
	csv := "purchase_date;description;installment;total_installments;amount;purchase_total_amount;purchase_reference\n" +
		"2026-11-26;À vista;1;1;54;;2026-12\n" +
		"2026-10-13;Parcelada;2;3;203,63;610,89;2026-12\n"
	count := func() int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM transactions WHERE user_id = $1`, userID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if _, err := service.ImportCreditCardCSV(ctx, userID, cardID, categoryID, "2026-12", strings.NewReader(csv), true); err != nil {
		t.Fatalf("prévia: %v", err)
	}
	if got := count(); got != 0 {
		t.Fatalf("prévia gravou %d lançamentos", got)
	}
	invalid := csv + "2026-11-26;Inválida;1;1;-10;;2026-12\n"
	if _, err := service.ImportCreditCardCSV(ctx, userID, cardID, categoryID, "2026-12", strings.NewReader(invalid), false); err == nil {
		t.Fatal("importação inválida foi aceita")
	}
	if got := count(); got != 0 {
		t.Fatalf("lote inválido gravou %d lançamentos", got)
	}
	if _, err := service.ImportCreditCardCSV(ctx, userID, cardID, categoryID, "2026-12", strings.NewReader(csv), false); err != nil {
		t.Fatalf("importação: %v", err)
	}
	if got := count(); got != 2 {
		t.Fatalf("lançamentos gravados = %d, esperado 2", got)
	}
	rows, err := pool.Query(ctx, `SELECT i.number, i.invoice_month, i.amount_cents, i.paid_date IS NULL
		FROM installments i JOIN transactions t ON t.id = i.transaction_id
		WHERE t.user_id = $1 AND t.description = 'Parcelada' ORDER BY i.number`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	months := []string{"2026-11", "2026-12", "2027-01"}
	idx := 0
	for rows.Next() {
		if idx >= len(months) {
			t.Fatal("parcelas excedentes")
		}
		var number int
		var month string
		var amount int64
		var unpaid bool
		if err := rows.Scan(&number, &month, &amount, &unpaid); err != nil {
			t.Fatal(err)
		}
		if number != idx+1 || month != months[idx] || amount != 20363 || !unpaid {
			t.Fatalf("parcela inesperada: %d %s %d em aberto=%v", number, month, amount, unpaid)
		}
		idx++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if idx != len(months) {
		t.Fatalf("parcelas gravadas = %d, esperado %d", idx, len(months))
	}
}
