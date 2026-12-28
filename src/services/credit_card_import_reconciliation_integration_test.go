package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"go-fcontrol-api/src/repositories"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

const reconciliationHeader = "purchase_date;description;installment;total_installments;amount;purchase_total_amount;purchase_reference"

// A leitura do JSON verifica o contrato exposto ao consumidor, independente dos nomes Go dos campos.
type reconciliationResult struct {
	DryRun       bool `json:"dry_run"`
	HasConflicts bool `json:"has_conflicts"`
	Lines        []struct {
		Line          int         `json:"line"`
		Status        string      `json:"status"`
		TransactionID *uuid.UUID  `json:"transaction_id"`
		Candidates    []uuid.UUID `json:"candidates"`
		Message       string      `json:"message"`
	} `json:"lines"`
}

type reconciliationFixture struct {
	ctx                      context.Context
	pool                     *pgxpool.Pool
	service                  *TransactionService
	user, card, category     uuid.UUID
	otherCategory, otherCard uuid.UUID
}

func newReconciliationFixture(t *testing.T) *reconciliationFixture {
	t.Helper()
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
	f := &reconciliationFixture{
		ctx: ctx, pool: pool,
		user: uuid.New(), card: uuid.New(), category: uuid.New(),
		otherCategory: uuid.New(), otherCard: uuid.New(),
	}
	f.service = NewTransactionService(repositories.NewTransactionRepository(pool), repositories.NewCategoryRepository(pool), repositories.NewCreditCardRepository(pool))
	f.exec(t, `INSERT INTO users (id, name, email, password_hash, created_at) VALUES ($1, 'Teste', $2, 'hash', now())`, f.user, f.user.String()+"@example.com")
	t.Cleanup(func() {
		if _, err := pool.Exec(ctx, `DELETE FROM transactions WHERE user_id = $1`, f.user); err != nil {
			t.Errorf("limpeza de lançamentos: %v", err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, f.user); err != nil {
			t.Errorf("limpeza de usuário: %v", err)
		}
	})
	f.exec(t, `INSERT INTO categories (id, user_id, name, color, type) VALUES ($1, $2, 'Inicial', '#000000', 'expense'), ($3, $2, 'Alterada', '#111111', 'expense')`, f.category, f.user, f.otherCategory)
	f.exec(t, `INSERT INTO credit_cards (id, user_id, name, closing_day, due_day, created_at) VALUES ($1, $2, 'Cartão', 10, 20, now()), ($3, $2, 'Outro cartão', 10, 20, now())`, f.card, f.user, f.otherCard)
	return f
}

func (f *reconciliationFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(f.ctx, sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (f *reconciliationFixture) run(t *testing.T, card, category uuid.UUID, month, csv string, dryRun bool) reconciliationResult {
	t.Helper()
	result, err := f.service.ImportCreditCardCSV(f.ctx, f.user, card, category, month, strings.NewReader(csv), dryRun)
	if err != nil {
		t.Fatalf("importação de %s (prévia=%v): %v", month, dryRun, err)
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"dry_run", "transactions", "lines", "has_conflicts"} {
		if _, ok := fields[field]; !ok {
			t.Fatalf("resposta sem %s: %s", field, data)
		}
	}
	var transactions []json.RawMessage
	if err := json.Unmarshal(fields["transactions"], &transactions); err != nil || transactions == nil {
		t.Fatalf("transactions deve ser uma lista: %s", fields["transactions"])
	}
	var got reconciliationResult
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.DryRun != dryRun {
		t.Fatalf("dry_run = %v, esperado %v", got.DryRun, dryRun)
	}
	return got
}

func (f *reconciliationFixture) reject(t *testing.T, card uuid.UUID, month, csv string) {
	t.Helper()
	_, err := f.service.ImportCreditCardCSV(f.ctx, f.user, card, f.category, month, strings.NewReader(csv), false)
	var validation *ValidationError
	if !errors.As(err, &validation) || len(validation.Fields) == 0 {
		t.Fatalf("erro = %v; esperada validação de conciliação", err)
	}
}

func (f *reconciliationFixture) counts(t *testing.T, card uuid.UUID, transactions, installments int) {
	t.Helper()
	var gotTransactions, gotInstallments int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*), coalesce(sum((SELECT count(*) FROM installments i WHERE i.transaction_id = t.id)), 0) FROM transactions t WHERE t.user_id = $1 AND t.credit_card_id = $2`, f.user, card).Scan(&gotTransactions, &gotInstallments); err != nil {
		t.Fatal(err)
	}
	if gotTransactions != transactions || gotInstallments != installments {
		t.Fatalf("cartão %s: %d compras e %d parcelas; esperadas %d e %d", card, gotTransactions, gotInstallments, transactions, installments)
	}
}

func (f *reconciliationFixture) onlyTransaction(t *testing.T, card uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := f.pool.QueryRow(f.ctx, `SELECT id FROM transactions WHERE user_id = $1 AND credit_card_id = $2`, f.user, card).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func requireReconciliationLine(t *testing.T, result reconciliationResult, status string, conflict bool) {
	t.Helper()
	if len(result.Lines) != 1 || result.Lines[0].Line != 2 || result.Lines[0].Status != status || result.HasConflicts != conflict {
		t.Fatalf("conciliação = %+v; esperada linha 2 %s, conflito=%v", result, status, conflict)
	}
	if result.Lines[0].Candidates == nil {
		t.Fatal("candidates deve ser uma lista, inclusive quando vazia")
	}
}

func requireCandidate(t *testing.T, candidates []uuid.UUID, id uuid.UUID) {
	t.Helper()
	for _, candidate := range candidates {
		if candidate == id {
			return
		}
	}
	t.Fatalf("candidatas = %v; ausente %s", candidates, id)
}

type reconciliationInstallment struct {
	Number int
	Month  string
	Amount int64
	Due    time.Time
	Paid   *time.Time
}

func (f *reconciliationFixture) installments(t *testing.T, transaction uuid.UUID) []reconciliationInstallment {
	t.Helper()
	rows, err := f.pool.Query(f.ctx, `SELECT number, invoice_month, amount_cents, due_date, paid_date FROM installments WHERE transaction_id = $1 ORDER BY number`, transaction)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var installments []reconciliationInstallment
	for rows.Next() {
		var installment reconciliationInstallment
		if err := rows.Scan(&installment.Number, &installment.Month, &installment.Amount, &installment.Due, &installment.Paid); err != nil {
			t.Fatal(err)
		}
		installments = append(installments, installment)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return installments
}

func TestCreditCardImportReconciliationStableID(t *testing.T) {
	f := newReconciliationFixture(t)
	header := reconciliationHeader + ";purchase_id\n"
	december := header + "2026-09-03;Compra parcelada;3;10;151,99;1519,90;2026-12;compra-estavel\n"
	november := header + "2026-09-03;Compra parcelada;2;10;151,99;1519,90;2026-11;compra-estavel\n"

	preview := f.run(t, f.card, f.category, "2026-12", december, true)
	requireReconciliationLine(t, preview, "new", false)
	f.counts(t, f.card, 0, 0)
	f.run(t, f.card, f.category, "2026-12", december, false)
	f.counts(t, f.card, 1, 10)
	transaction := f.onlyTransaction(t, f.card)

	// Simula alterações já realizadas pelo usuário antes da próxima importação.
	paid := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	f.exec(t, `UPDATE transactions SET category_id = $1 WHERE id = $2`, f.otherCategory, transaction)
	f.exec(t, `UPDATE installments SET paid_date = $1 WHERE transaction_id = $2 AND number = 3`, paid, transaction)
	before := f.installments(t, transaction)
	if len(before) != 10 || before[1].Month != "2026-11" || before[2].Month != "2026-12" || before[2].Paid == nil || !before[2].Paid.Equal(paid) {
		t.Fatalf("parcelas iniciais inesperadas: %+v", before)
	}

	for _, invoice := range []struct{ month, csv string }{{"2026-11", november}, {"2026-12", december}, {"2026-12", december}} {
		preview = f.run(t, f.card, f.category, invoice.month, invoice.csv, true)
		requireReconciliationLine(t, preview, "existing", false)
		if preview.Lines[0].TransactionID != nil && *preview.Lines[0].TransactionID != transaction {
			t.Fatalf("compra existente incorreta: %+v", preview.Lines[0])
		}
		f.run(t, f.card, f.category, invoice.month, invoice.csv, false)
		f.counts(t, f.card, 1, 10)
	}
	if after := f.installments(t, transaction); !reflect.DeepEqual(before, after) {
		t.Fatalf("parcelas alteradas: antes=%+v depois=%+v", before, after)
	}
	var category uuid.UUID
	if err := f.pool.QueryRow(f.ctx, `SELECT category_id FROM transactions WHERE id = $1`, transaction).Scan(&category); err != nil {
		t.Fatal(err)
	}
	if category != f.otherCategory {
		t.Fatalf("categoria alterada: %s", category)
	}
}

func TestCreditCardImportReconciliationLegacyAndExplicitNew(t *testing.T) {
	f := newReconciliationFixture(t)
	legacy := reconciliationHeader + "\n2026-09-03;Compra legada;3;10;151,99;1519,90;2026-12\n"
	f.run(t, f.card, f.category, "2026-12", legacy, false)
	id := f.onlyTransaction(t, f.card)
	novemberRow := "2026-09-03;Compra legada;2;10;151,99;1519,90;2026-11"
	unresolved := reconciliationHeader + "\n" + novemberRow + "\n"
	preview := f.run(t, f.card, f.category, "2026-11", unresolved, true)
	requireReconciliationLine(t, preview, "review", true)
	requireCandidate(t, preview.Lines[0].Candidates, id)
	f.reject(t, f.card, "2026-11", unresolved)
	f.counts(t, f.card, 1, 10)
	batch := reconciliationHeader + "\n2026-10-01;Compra nova;1;1;20,00;;2026-11\n" + novemberRow + "\n"
	f.reject(t, f.card, "2026-11", batch)
	f.counts(t, f.card, 1, 10)

	// A escolha manual também associa um novo purchase_id à compra legada.
	confirmed := reconciliationHeader + ";purchase_id;transaction_id\n" + novemberRow + ";legada-1;" + id.String() + "\n"
	f.run(t, f.card, f.category, "2026-11", confirmed, false)
	f.counts(t, f.card, 1, 10)
	withStableID := reconciliationHeader + ";purchase_id\n" + novemberRow + ";legada-1\n"
	preview = f.run(t, f.card, f.category, "2026-11", withStableID, true)
	requireReconciliationLine(t, preview, "existing", false)
	f.run(t, f.card, f.category, "2026-11", withStableID, false)
	f.counts(t, f.card, 1, 10)

	// Sem identificador, até uma candidata exata deve ser confirmada. Uma segunda
	// compra genuína e indistinguível pode ser criada explicitamente, sem vínculo.
	preview = f.run(t, f.card, f.category, "2026-11", unresolved, true)
	requireReconciliationLine(t, preview, "review", true)
	requireCandidate(t, preview.Lines[0].Candidates, id)
	distinct := reconciliationHeader + ";purchase_id;transaction_id;action\n" + novemberRow + ";;;new\n"
	f.run(t, f.card, f.category, "2026-11", distinct, false)
	f.counts(t, f.card, 2, 20)
	preview = f.run(t, f.card, f.category, "2026-11", unresolved, true)
	requireReconciliationLine(t, preview, "review", true)
	if len(preview.Lines[0].Candidates) != 2 {
		t.Fatalf("esperadas duas candidatas distintas: %+v", preview.Lines[0])
	}
	requireCandidate(t, preview.Lines[0].Candidates, id)
	f.reject(t, f.card, "2026-11", unresolved)
	f.counts(t, f.card, 2, 20)
}

func TestCreditCardImportReconciliationBatchAndIsolation(t *testing.T) {
	f := newReconciliationFixture(t)
	other := newReconciliationFixture(t)
	row := "2026-09-03;Compra;3;10;151,99;1519,90;2026-12"
	header := reconciliationHeader + ";purchase_id\n"
	csv := header + row + ";id-compartilhado\n"
	f.run(t, f.card, f.category, "2026-12", csv, false)
	id := f.onlyTransaction(t, f.card)

	// O mesmo identificador não pode atravessar cartões nem usuários.
	for _, target := range []struct {
		fixture *reconciliationFixture
		card    uuid.UUID
	}{{f, f.otherCard}, {other, other.card}} {
		preview := target.fixture.run(t, target.card, target.fixture.category, "2026-12", csv, true)
		requireReconciliationLine(t, preview, "new", false)
		if len(preview.Lines[0].Candidates) != 0 {
			t.Fatalf("candidatas de outro escopo: %+v", preview.Lines[0])
		}
		target.fixture.run(t, target.card, target.fixture.category, "2026-12", csv, false)
		target.fixture.counts(t, target.card, 1, 10)
	}

	// A primeira linha seria nova: qualquer falha na segunda deve impedir todo o lote.
	newRow := "2026-11-01;Compra sem correspondência;1;1;25,00;;2026-12"
	tests := []struct {
		name string
		csv  string
	}{
		{"valor incompatível com purchase_id", header + newRow + ";outra\n" + "2026-09-03;Compra;3;10;152,00;1520,00;2026-12;id-compartilhado\n"},
		{"uuid inexistente", reconciliationHeader + ";purchase_id;transaction_id\n" + newRow + ";nova;\n" + row + ";;" + uuid.NewString() + "\n"},
		{"uuid inválido", reconciliationHeader + ";purchase_id;transaction_id\n" + newRow + ";nova;\n" + row + ";;não-é-uuid\n"},
		{"compra incompatível", reconciliationHeader + ";purchase_id;transaction_id\n" + newRow + ";nova;\n" + "2026-09-03;Compra;3;10;152,00;1520,00;2026-12;;" + id.String() + "\n"},
		{"compra de outro cartão", reconciliationHeader + ";purchase_id;transaction_id\n" + newRow + ";nova;\n" + row + ";;" + f.onlyTransaction(t, f.otherCard).String() + "\n"},
		{"compra de outro usuário", reconciliationHeader + ";purchase_id;transaction_id\n" + newRow + ";nova;\n" + row + ";;" + other.onlyTransaction(t, other.card).String() + "\n"},
		{"transaction_id com action new", reconciliationHeader + ";purchase_id;transaction_id;action\n" + newRow + ";nova;;\n" + row + ";;" + id.String() + ";new\n"},
		{"purchase_id vinculado com action new", reconciliationHeader + ";purchase_id;transaction_id;action\n" + newRow + ";nova;;\n" + row + ";id-compartilhado;;new\n"},
	}
	conflictPreview := f.run(t, f.card, f.category, "2026-12", tests[0].csv, true)
	if !conflictPreview.HasConflicts || len(conflictPreview.Lines) != 2 || conflictPreview.Lines[1].Status != "review" {
		t.Fatalf("prévia deve expor valor incompatível: %+v", conflictPreview)
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f.reject(t, f.card, "2026-12", tc.csv)
			f.counts(t, f.card, 1, 10)
		})
	}
	f.run(t, f.card, f.category, "2026-12", reconciliationHeader+"\n"+newRow+"\n", false)
	f.counts(t, f.card, 2, 11)
}

func TestCreditCardImportReconciliationIdenticalRowsInOneBatch(t *testing.T) {
	f := newReconciliationFixture(t)
	row := "2026-11-01;Compra repetida;1;1;25,00;;2026-12"
	csv := reconciliationHeader + "\n" + row + "\n" + row + "\n"
	preview := f.run(t, f.card, f.category, "2026-12", csv, true)
	if !preview.HasConflicts || len(preview.Lines) != 2 || (preview.Lines[0].Status != "review" && preview.Lines[1].Status != "review") {
		t.Fatalf("linhas idênticas sem identidade não foram expostas para revisão: %+v", preview)
	}
	f.reject(t, f.card, "2026-12", csv)
	f.counts(t, f.card, 0, 0)
	conflictingID := reconciliationHeader + ";purchase_id\n" + row + ";id-duplicado\n" + strings.Replace(row, "25,00", "26,00", 1) + ";id-duplicado\n"
	preview = f.run(t, f.card, f.category, "2026-12", conflictingID, true)
	if !preview.HasConflicts {
		t.Fatalf("identidade repetida com valores incompatíveis não foi exposta: %+v", preview)
	}
	f.reject(t, f.card, "2026-12", conflictingID)
	f.counts(t, f.card, 0, 0)
	confirmed := reconciliationHeader + ";purchase_id;transaction_id;action\n" + row + ";;;new\n" + row + ";;;new\n"
	f.run(t, f.card, f.category, "2026-12", confirmed, false)
	f.counts(t, f.card, 2, 2)
}

func TestCreditCardImportReconciliationConcurrentConfirmation(t *testing.T) {
	f := newReconciliationFixture(t)
	csv := reconciliationHeader + ";purchase_id\n2026-09-03;Compra concorrente;3;10;151,99;1519,90;2026-12;concorrente-1\n"
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			_, err := f.service.ImportCreditCardCSV(f.ctx, f.user, f.card, f.category, "2026-12", strings.NewReader(csv), false)
			results <- err
		}()
	}
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Error(fmt.Errorf("confirmação concorrente: %w", err))
		}
	}
	f.counts(t, f.card, 1, 10)
}
