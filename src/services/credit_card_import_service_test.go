package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
)

const importTestHeader = "purchase_date;description;installment;total_installments;amount;purchase_total_amount;purchase_reference\n"
const importTestRow = "2026-11-26;Loja;1;1;3,77;;2026-12\n"

type importTestTransactions struct {
	transactionStore
	mu      sync.Mutex
	calls   int
	created []models.Transaction
	links   map[string]uuid.UUID
	err     error
}

func (s *importTestTransactions) ReconcileCreditCardImport(_ context.Context, userID, cardID uuid.UUID, dryRun bool, lookups []models.CreditCardImportLookup, resolve func([][]models.CreditCardImportMatch) ([]models.CreditCardImportWrite, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	matches := make([][]models.CreditCardImportMatch, len(lookups))
	for i, lookup := range lookups {
		for _, transaction := range s.created {
			if transaction.UserID != userID || transaction.CreditCardID == nil || *transaction.CreditCardID != cardID {
				continue
			}
			purchaseID := ""
			for id, transactionID := range s.links {
				if transactionID == transaction.ID {
					purchaseID = id
				}
			}
			if importMatches(lookup, transaction) || (lookup.TransactionID != nil && *lookup.TransactionID == transaction.ID) || (lookup.PurchaseID != "" && lookup.PurchaseID == purchaseID) {
				matches[i] = append(matches[i], models.CreditCardImportMatch{Transaction: transaction, PurchaseID: purchaseID})
			}
		}
	}
	writes, err := resolve(matches)
	if err != nil || dryRun {
		return err
	}
	if len(writes) == 0 {
		return nil
	}
	s.calls++
	if s.err != nil {
		return s.err
	}
	if s.links == nil {
		s.links = make(map[string]uuid.UUID)
	}
	for _, write := range writes {
		if write.Create {
			s.created = append(s.created, write.Transaction)
		}
		if write.Update {
			for i := range s.created {
				if s.created[i].ID == write.Transaction.ID {
					s.created[i] = write.Transaction
				}
			}
		}
		if write.Link {
			s.links[write.PurchaseID] = write.Transaction.ID
		}
	}
	return nil
}

type importTestCategories struct {
	mu       sync.Mutex
	category models.Category
	calls    int
	err      error
}

func (s *importTestCategories) FindByIDAndUser(_ context.Context, id, userID uuid.UUID) (models.Category, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.err != nil {
		return models.Category{}, s.err
	}
	if s.category.ID != id || s.category.UserID != userID {
		return models.Category{}, repositories.ErrNotFound
	}
	return s.category, nil
}

type importTestCards struct {
	creditCardFinder
	mu    sync.Mutex
	card  models.CreditCard
	calls int
	err   error
}

func (s *importTestCards) FindByID(_ context.Context, id, userID uuid.UUID) (models.CreditCard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.err != nil {
		return models.CreditCard{}, s.err
	}
	if s.card.ID != id || s.card.UserID != userID {
		return models.CreditCard{}, repositories.ErrNotFound
	}
	return s.card, nil
}

type importTestFixture struct {
	service                    *TransactionService
	transactions               *importTestTransactions
	categories                 *importTestCategories
	cards                      *importTestCards
	userID, cardID, categoryID uuid.UUID
}

func newImportTestFixture() *importTestFixture {
	userID, cardID, categoryID := uuid.New(), uuid.New(), uuid.New()
	transactions := &importTestTransactions{}
	categories := &importTestCategories{category: models.Category{ID: categoryID, UserID: userID, Type: string(models.ExpenseTransaction)}}
	cards := &importTestCards{card: models.CreditCard{ID: cardID, UserID: userID, ClosingDay: 10, DueDay: 31}}
	return &importTestFixture{
		service:      NewTransactionService(transactions, categories, cards),
		transactions: transactions, categories: categories, cards: cards,
		userID: userID, cardID: cardID, categoryID: categoryID,
	}
}

func (f *importTestFixture) run(csv, month string, dryRun bool) (models.CreditCardImportResult, error) {
	return f.service.ImportCreditCardCSV(context.Background(), f.userID, f.cardID, f.categoryID, month, strings.NewReader(csv), dryRun)
}

func requireImportField(t *testing.T, err error, field string) {
	t.Helper()
	var validation *ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("erro = %v; esperado ValidationError em %s", err, field)
	}
	for _, f := range validation.Fields {
		if f.Field == field && f.Message != "" {
			return
		}
	}
	t.Fatalf("campos = %+v; esperado %s com mensagem", validation.Fields, field)
}

func TestCreditCardImportRealisticFile(t *testing.T) {
	csv := importTestHeader +
		"2026-11-26;CUSTO TRANS. EXTERIOR-IOF ;1;1;3,77;;2026-12\n" +
		"2026-10-13;BelaTintasLtda;2;3;203,63;610,89;2026-12\n" +
		"2026-09-03;UNIDAS LOCADORA SA;3;10;151,99;1519,9;2026-12\n"
	for _, dryRun := range []bool{true, false} {
		t.Run(fmt.Sprintf("dryRun=%v", dryRun), func(t *testing.T) {
			f := newImportTestFixture()
			got, err := f.run(csv, "2026-12", dryRun)
			if err != nil {
				t.Fatalf("importação: %v", err)
			}
			if got.DryRun != dryRun || len(got.Transactions) != 3 {
				t.Fatalf("resultado = %+v", got)
			}
			if dryRun && f.transactions.calls != 0 {
				t.Fatal("prévia gravou lançamentos")
			}
			if !dryRun && (f.transactions.calls != 1 || len(f.transactions.created) != 3) {
				t.Fatalf("confirmação: chamadas = %d, lançamentos = %d", f.transactions.calls, len(f.transactions.created))
			}
			if f.categories.calls != 1 || f.cards.calls != 1 {
				t.Fatalf("consultas de categoria/cartão = %d/%d; esperado 1/1", f.categories.calls, f.cards.calls)
			}
			for _, tx := range got.Transactions {
				if tx.UserID != f.userID || tx.CategoryID != f.categoryID || tx.CreditCardID == nil || *tx.CreditCardID != f.cardID || tx.Type != models.ExpenseTransaction || tx.PaymentMethod != models.CreditCardPayment {
					t.Fatalf("dados do lançamento incorretos: %+v", tx)
				}
				for _, inst := range tx.Installments {
					if inst.PaidDate != nil {
						t.Fatalf("parcela importada indevidamente paga: %+v", inst)
					}
				}
			}
			if got.Transactions[0].AmountCents != 377 || got.Transactions[0].Description != "CUSTO TRANS. EXTERIOR-IOF" {
				t.Fatalf("compra incorreta: %+v", got.Transactions)
			}
			second := got.Transactions[1]
			if second.TransactionDate.Format("2006-01-02") != "2026-10-13" || second.AmountCents != 61089 || second.InstallmentCount != 3 || second.InvoiceMonth != "2026-11" {
				t.Fatalf("compra 2/3 incorreta: %+v", second)
			}
			checkCardSchedule(t, second.Installments, []string{"2026-11", "2026-12", "2027-01"}, []string{"2026-11-30", "2026-12-31", "2027-01-31"}, []int64{20363, 20363, 20363})
			third := got.Transactions[2]
			if third.InvoiceMonth != "2026-10" || third.AmountCents != 151990 || len(third.Installments) != 10 || third.Installments[2].InvoiceMonth != "2026-12" || third.Installments[2].AmountCents != 15199 || third.Installments[4].DueDate.Format("2006-01-02") != "2027-02-28" {
				t.Fatalf("compra 3/10 incorreta: %+v", third)
			}
		})
	}
}

func TestCreditCardImportValidation(t *testing.T) {
	tests := []struct{ name, csv, month, field string }{
		{"arquivo vazio", "", "2026-12", "csv"},
		{"sem dados", importTestHeader, "2026-12", "csv"},
		{"cabeçalho diferente", strings.Replace(importTestHeader, "purchase_date", "date", 1) + importTestRow, "2026-12", "csv"},
		{"cabeçalho inválido UTF-8", "\xff" + importTestHeader + importTestRow, "2026-12", "csv"},
		{"mês obrigatório", importTestHeader + importTestRow, "", "invoice_month"},
		{"mês inválido", importTestHeader + importTestRow, "2026-2", "invoice_month"},
		{"ano zero", importTestHeader + importTestRow, "0000-01", "invoice_month"},
		{"CSV malformado", importTestHeader + "2026-11-26;\"loja;1;1;3,77;;2026-12\n", "2026-12", "lines[2]"},
		{"colunas ausentes", importTestHeader + "2026-11-26;loja;1\n", "2026-12", "lines[2]"},
		{"UTF-8 inválido", importTestHeader + "2026-11-26;\xff;1;1;3,77;;2026-12\n", "2026-12", "lines[2].description"},
		{"caractere nulo", importTestHeader + "2026-11-26;lo\x00ja;1;1;3,77;;2026-12\n", "2026-12", "lines[2].description"},
		{"data inválida", importTestHeader + "2026-02-30;loja;1;1;3,77;;2026-12\n", "2026-12", "lines[2].purchase_date"},
		{"data fora do padrão", importTestHeader + "26/11/2026;loja;1;1;3,77;;2026-12\n", "2026-12", "lines[2].purchase_date"},
		{"descrição vazia", importTestHeader + "2026-11-26;   ;1;1;3,77;;2026-12\n", "2026-12", "lines[2].description"},
		{"parcela zero", importTestHeader + "2026-11-26;loja;0;1;3,77;;2026-12\n", "2026-12", "lines[2].installment"},
		{"parcela superior ao total", importTestHeader + "2026-11-26;loja;2;1;3,77;;2026-12\n", "2026-12", "lines[2].installment"},
		{"total de parcelas inválido", importTestHeader + "2026-11-26;loja;1;361;3,77;1000;2026-12\n", "2026-12", "lines[2].total_installments"},
		{"valor negativo", importTestHeader + "2026-11-26;loja;1;1;-3,77;;2026-12\n", "2026-12", "lines[2].amount"},
		{"valor zero", importTestHeader + "2026-11-26;loja;1;1;0;;2026-12\n", "2026-12", "lines[2].amount"},
		{"valor decimal com ponto", importTestHeader + "2026-11-26;loja;1;1;3.77;;2026-12\n", "2026-12", "lines[2].amount"},
		{"valor com precisão excessiva", importTestHeader + "2026-11-26;loja;1;1;3,777;;2026-12\n", "2026-12", "lines[2].amount"},
		{"valor com sinal", importTestHeader + "2026-11-26;loja;1;1;+3;;2026-12\n", "2026-12", "lines[2].amount"},
		{"overflow", importTestHeader + "2026-11-26;loja;1;1;92233720368547758,08;;2026-12\n", "2026-12", "lines[2].amount"},
		{"total ausente", importTestHeader + "2026-11-26;loja;2;3;3,77;;2026-12\n", "2026-12", "lines[2].purchase_total_amount"},
		{"total negativo", importTestHeader + "2026-11-26;loja;2;3;3,77;-11,31;2026-12\n", "2026-12", "lines[2].purchase_total_amount"},
		{"total divergente único", importTestHeader + "2026-11-26;loja;1;1;3,77;3,78;2026-12\n", "2026-12", "lines[2]"},
		{"referência divergente", importTestHeader + "2026-11-26;loja;1;1;3,77;;2027-01\n", "2026-12", "lines[2].purchase_reference"},
		{"primeira fatura fora do intervalo", importTestHeader + "2026-11-26;loja;2;3;3;9;0001-01\n", "0001-01", "lines[2].installment"},
		{"última fatura fora do intervalo", importTestHeader + "2026-11-26;loja;1;3;3;9;9999-12\n", "9999-12", "lines[2].installment"},
		{"limite de linhas", importTestHeader + strings.Repeat(importTestRow, 501), "2026-12", "lines[502]"},
		{"erro após linha válida", importTestHeader + importTestRow + "2026-11-26;loja;1;1;3,777;;2026-12\n", "2026-12", "lines[3].amount"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newImportTestFixture()
			_, err := f.run(tt.csv, tt.month, false)
			requireImportField(t, err, tt.field)
			if f.transactions.calls != 0 {
				t.Fatal("houve gravação apesar de erro no arquivo")
			}
		})
	}
}

func TestCreditCardImportAcceptsMaximumRows(t *testing.T) {
	f := newImportTestFixture()
	var csv strings.Builder
	csv.WriteString(importTestHeader)
	for i := range 500 {
		fmt.Fprintf(&csv, "2026-11-26;Loja %d;1;1;3,77;;2026-12\n", i)
	}
	got, err := f.run(csv.String(), "2026-12", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Transactions) != 500 || len(f.transactions.created) != 500 || f.transactions.calls != 1 {
		t.Fatalf("resultado = %d, gravados = %d, chamadas = %d", len(got.Transactions), len(f.transactions.created), f.transactions.calls)
	}
	if f.cards.calls != 1 || f.categories.calls != 1 {
		t.Fatalf("consultas de cartão/categoria = %d/%d", f.cards.calls, f.categories.calls)
	}
}

func TestCreditCardImportValuesAndRounding(t *testing.T) {
	csv := importTestHeader +
		"2026-11-01;inteiro;1;1;54;;\n" +
		"2026-11-01;uma casa;1;1;202,2;;2026-12\n" +
		"2026-11-01;última com resto;3;3;3,34;10,00;2026-12\n" +
		"2026-11-01;limite;1;1;92233720368547758,07;;2026-12\n"
	f := newImportTestFixture()
	got, err := f.run(csv, "2026-12", true)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{5400, 20220, 1000, 9223372036854775807}
	for i, total := range want {
		if got.Transactions[i].AmountCents != total {
			t.Fatalf("linha %d = %d centavos; esperado %d", i+2, got.Transactions[i].AmountCents, total)
		}
	}
	checkCardSchedule(t, got.Transactions[2].Installments, []string{"2026-10", "2026-11", "2026-12"}, []string{"2026-10-31", "2026-11-30", "2026-12-31"}, []int64{333, 333, 334})
}

func TestCreditCardImportReconcilesAcrossMonths(t *testing.T) {
	f := newImportTestFixture()
	header := strings.TrimSuffix(importTestHeader, "\n") + ";purchase_id;transaction_id;action\n"
	first := "2026-10-13;Loja;1;3;3,33;10,00;2026-11;;;\n"
	created, err := f.run(header+first, "2026-11", false)
	if err != nil {
		t.Fatal(err)
	}
	id := created.Transactions[0].ID
	oldCategory := uuid.New()
	paid := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	f.transactions.created[0].CategoryID = oldCategory
	f.transactions.created[0].Installments[0].PaidDate = &paid
	second := "2026-10-13;Loja;2;3;3,33;10,00;2026-12;compra-123;;\n"
	preview, err := f.run(header+second, "2026-12", true)
	if err != nil || !preview.HasConflicts || preview.Lines[0].Status != "review" || len(preview.Lines[0].Candidates) != 1 || preview.Lines[0].Candidates[0] != id {
		t.Fatalf("prévia = %+v, erro = %v", preview, err)
	}
	_, err = f.run(header+second, "2026-12", false)
	requireImportField(t, err, "lines[2]")
	if len(f.transactions.created) != 1 || len(f.transactions.links) != 0 {
		t.Fatal("confirmação ambígua alterou dados")
	}
	second = fmt.Sprintf("2026-10-13;Loja;2;3;3,33;10,00;2026-12;compra-123;%s;\n", id)
	confirmed, err := f.run(header+second, "2026-12", false)
	if err != nil || confirmed.Lines[0].Status != "existing" || f.transactions.links["compra-123"] != id {
		t.Fatalf("confirmação = %+v, erro = %v", confirmed, err)
	}
	third := "2026-10-13;Loja;3;3;3,34;10,00;2027-01;compra-123;;\n"
	for range 2 {
		got, err := f.run(header+third, "2027-01", false)
		if err != nil || got.HasConflicts || got.Lines[0].Status != "existing" || got.Transactions[0].ID != id || got.Transactions[0].CategoryID != oldCategory || got.Transactions[0].Installments[0].PaidDate == nil || !got.Transactions[0].Installments[0].PaidDate.Equal(paid) || len(f.transactions.created) != 1 {
			t.Fatalf("reimportação = %+v, erro = %v", got, err)
		}
	}
}

func requireInstallmentAmounts(t *testing.T, got []models.Installment, want []int64, imported []bool) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("parcelas = %d; esperadas %d", len(got), len(want))
	}
	for i := range want {
		if got[i].AmountCents != want[i] || got[i].Imported != imported[i] {
			t.Fatalf("parcela %d = %d centavos, importada=%v; esperada %d, importada=%v", i+1, got[i].AmountCents, got[i].Imported, want[i], imported[i])
		}
	}
}

func TestCreditCardImportKeepsBankInstallmentAmount(t *testing.T) {
	f := newImportTestFixture()
	got, err := f.run(importTestHeader+"2026-10-13;Loja;1;3;3,34;10,00;2026-11\n", "2026-11", false)
	if err != nil || got.HasConflicts {
		t.Fatalf("resultado = %+v, erro = %v", got, err)
	}
	requireInstallmentAmounts(t, f.transactions.created[0].Installments, []int64{334, 333, 333}, []bool{true, false, false})
}

func TestCreditCardImportRejectsPaidInstallmentWithOtherAmount(t *testing.T) {
	f := newImportTestFixture()
	header := strings.TrimSuffix(importTestHeader, "\n") + ";purchase_id;transaction_id\n"
	if _, err := f.run(header+"2026-10-13;Loja;1;3;3,33;10,00;2026-11;;\n", "2026-11", false); err != nil {
		t.Fatal(err)
	}
	id := f.transactions.created[0].ID
	paid := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	f.transactions.created[0].Installments[1].PaidDate = &paid
	csv := header + fmt.Sprintf("2026-10-13;Loja;2;3;3,34;10,00;2026-12;;%s\n", id)
	preview, err := f.run(csv, "2026-12", true)
	if err != nil || !preview.HasConflicts || preview.Lines[0].Status != "review" {
		t.Fatalf("prévia = %+v, erro = %v", preview, err)
	}
	_, err = f.run(csv, "2026-12", false)
	requireImportField(t, err, "lines[2]")
	if f.transactions.calls != 1 {
		t.Fatal("houve gravação apesar de conflito na parcela paga")
	}
	requireInstallmentAmounts(t, f.transactions.created[0].Installments, []int64{333, 333, 334}, []bool{true, false, false})
}

func TestCreditCardImportRejectsWhenNoFreeInstallmentAbsorbs(t *testing.T) {
	f := newImportTestFixture()
	header := strings.TrimSuffix(importTestHeader, "\n") + ";purchase_id;transaction_id\n"
	if _, err := f.run(header+"2026-10-13;Loja;1;2;4,00;10,00;2026-11;;\n", "2026-11", false); err != nil {
		t.Fatal(err)
	}
	id := f.transactions.created[0].ID
	_, err := f.run(header+fmt.Sprintf("2026-10-13;Loja;2;2;5,50;10,00;2026-12;;%s\n", id), "2026-12", false)
	requireImportField(t, err, "lines[2]")
	if f.transactions.calls != 1 {
		t.Fatal("houve gravação apesar de a diferença não ter parcela para absorver")
	}
}

func TestCreditCardImportRejectsConflictingAmountsForSameInstallment(t *testing.T) {
	f := newImportTestFixture()
	header := strings.TrimSuffix(importTestHeader, "\n") + ";purchase_id\n"
	csv := header + "2026-10-13;Loja;1;3;3,33;10,00;2026-11;compra-x\n" + "2026-10-13;Loja;1;3;3,34;10,00;2026-11;compra-x\n"
	preview, err := f.run(csv, "2026-11", true)
	if err != nil || !preview.HasConflicts || preview.Lines[1].Status != "review" {
		t.Fatalf("prévia = %+v, erro = %v", preview, err)
	}
	_, err = f.run(csv, "2026-11", false)
	requireImportField(t, err, "lines[3]")
	if f.transactions.calls != 0 {
		t.Fatal("houve gravação apesar de valores conflitantes para a mesma parcela")
	}
}

func TestCreditCardImportMatchesActualInstallment(t *testing.T) {
	f := newImportTestFixture()
	header := strings.TrimSuffix(importTestHeader, "\n") + ";purchase_id;transaction_id\n"
	first := "2026-10-13;Loja;1;3;3,33;10,00;2026-11;;\n"
	created, err := f.run(header+first, "2026-11", false)
	if err != nil {
		t.Fatal(err)
	}
	id := created.Transactions[0].ID
	f.transactions.created[0].Installments[1].AmountCents = 332
	f.transactions.created[0].Installments[2].AmountCents = 335
	second := "2026-10-13;Loja;2;3;3,32;10,00;2026-12;externa;"
	preview, err := f.run(header+second+"\n", "2026-12", true)
	if err != nil || !preview.HasConflicts || len(preview.Lines[0].Candidates) != 1 || preview.Lines[0].Candidates[0] != id {
		t.Fatalf("prévia = %+v, erro = %v", preview, err)
	}
	got, err := f.run(header+second+id.String()+"\n", "2026-12", false)
	if err != nil || got.Lines[0].Status != "existing" || got.Transactions[0].Installments[1].AmountCents != 332 {
		t.Fatalf("vínculo = %+v, erro = %v", got, err)
	}
	bad := "2026-10-13;Loja;2;3;3,31;10,00;2026-12;externa;\n"
	got, err = f.run(header+bad, "2026-12", true)
	if err != nil || got.HasConflicts || got.Lines[0].Status != "existing" {
		t.Fatalf("parcela ajustada pelo banco = %+v, erro = %v", got, err)
	}
	requireInstallmentAmounts(t, got.Transactions[0].Installments, []int64{333, 331, 336}, []bool{true, true, false})
}

func TestCreditCardImportDistinctAndAmbiguousRows(t *testing.T) {
	header := strings.TrimSuffix(importTestHeader, "\n") + ";purchase_id;transaction_id;action\n"
	row := "2026-11-26;Loja;1;1;3,77;;2026-12"
	t.Run("sem identidade exige escolha", func(t *testing.T) {
		f := newImportTestFixture()
		csv := header + row + ";;;\n" + row + ";;;\n"
		preview, err := f.run(csv, "2026-12", true)
		if err != nil || !preview.HasConflicts || preview.Lines[0].Status != "review" || preview.Lines[1].Status != "review" {
			t.Fatalf("prévia = %+v, erro = %v", preview, err)
		}
		_, err = f.run(csv, "2026-12", false)
		requireImportField(t, err, "lines[2]")
		if len(f.transactions.created) != 0 {
			t.Fatal("lote ambíguo gravado")
		}
	})
	for _, suffixes := range [][2]string{{";a;;\n", ";b;;\n"}, {";;;new\n", ";;;new\n"}} {
		f := newImportTestFixture()
		got, err := f.run(header+row+suffixes[0]+row+suffixes[1], "2026-12", false)
		if err != nil || got.HasConflicts || len(f.transactions.created) != 2 || f.transactions.created[0].ID == f.transactions.created[1].ID {
			t.Fatalf("compras distintas = %+v, erro = %v", got, err)
		}
	}
	t.Run("mesmo purchase_id conflitante não grava lote", func(t *testing.T) {
		f := newImportTestFixture()
		csv := header + row + ";a;;\n" + strings.Replace(row, "3,77", "3,78", 1) + ";a;;\n"
		preview, err := f.run(csv, "2026-12", true)
		if err != nil || !preview.HasConflicts || preview.Lines[1].Status != "review" {
			t.Fatalf("prévia = %+v, erro = %v", preview, err)
		}
		_, err = f.run(csv, "2026-12", false)
		requireImportField(t, err, "lines[3]")
		if len(f.transactions.created) != 0 {
			t.Fatal("lote conflitante gravado")
		}
	})
}

func TestCreditCardImportRejectsOtherCardTransaction(t *testing.T) {
	f := newImportTestFixture()
	created, err := f.run(importTestHeader+importTestRow, "2026-12", false)
	if err != nil {
		t.Fatal(err)
	}
	id := created.Transactions[0].ID
	otherCard := uuid.New()
	f.transactions.created[0].CreditCardID = &otherCard
	header := strings.TrimSuffix(importTestHeader, "\n") + ";purchase_id;transaction_id\n"
	csv := header + strings.TrimSuffix(importTestRow, "\n") + ";externa;" + id.String() + "\n"
	preview, err := f.run(csv, "2026-12", true)
	if err != nil || !preview.HasConflicts || preview.Lines[0].Status != "review" || len(preview.Lines[0].Candidates) != 0 {
		t.Fatalf("prévia = %+v, erro = %v", preview, err)
	}
	_, err = f.run(csv, "2026-12", false)
	requireImportField(t, err, "lines[2]")
	if len(f.transactions.created) != 1 || len(f.transactions.links) != 0 {
		t.Fatal("compra de outro cartão foi vinculada")
	}
}

func TestCreditCardImportConcurrentSameIdentity(t *testing.T) {
	f := newImportTestFixture()
	csv := strings.TrimSuffix(importTestHeader, "\n") + ";purchase_id\n" + strings.TrimSuffix(importTestRow, "\n") + ";mesma-compra\n"
	start := make(chan struct{})
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			_, err := f.run(csv, "2026-12", false)
			errs <- err
		}()
	}
	close(start)
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if len(f.transactions.created) != 1 || f.transactions.links["mesma-compra"] != f.transactions.created[0].ID {
		t.Fatalf("compras concorrentes: %+v", f.transactions.created)
	}
}

func TestCreditCardImportIdentityColumns(t *testing.T) {
	base := strings.TrimSuffix(importTestHeader, "\n")
	row := strings.TrimSuffix(importTestRow, "\n")
	for _, suffix := range []string{"", ";purchase_id", ";purchase_id;transaction_id", ";purchase_id;transaction_id;action"} {
		t.Run(fmt.Sprintf("colunas=%d", 7+strings.Count(suffix, ";")), func(t *testing.T) {
			f := newImportTestFixture()
			csv := base + suffix + "\n" + row + strings.Repeat(";", strings.Count(suffix, ";")) + "\n"
			got, err := f.run(csv, "2026-12", true)
			if err != nil || got.HasConflicts || len(got.Lines) != 1 || got.Lines[0].Status != "new" {
				t.Fatalf("prévia = %+v, erro = %v", got, err)
			}
		})
	}
	f := newImportTestFixture()
	for _, tc := range []struct{ header, row, field string }{
		{base + ";transaction_id\n", row + ";\n", "csv"},
		{base + ";purchase_id\n", row + ";" + strings.Repeat("a", 129) + "\n", "lines[2].purchase_id"},
		{base + ";purchase_id;transaction_id\n", row + ";;inválido\n", "lines[2].transaction_id"},
		{base + ";purchase_id;transaction_id;action\n", row + ";;;desconhecida\n", "lines[2].action"},
	} {
		_, err := f.run(tc.header+tc.row, "2026-12", true)
		requireImportField(t, err, tc.field)
	}
}

func TestCreditCardImportIdentityConflicts(t *testing.T) {
	header := strings.TrimSuffix(importTestHeader, "\n") + ";purchase_id;transaction_id;action\n"
	row := "2026-11-26;Loja;1;1;3,77;;2026-12"
	f := newImportTestFixture()
	created, err := f.run(header+row+";a;;\n", "2026-12", false)
	if err != nil {
		t.Fatal(err)
	}
	id := created.Transactions[0].ID
	for _, suffix := range []string{";a;;new\n", ";b;" + id.String() + ";\n", ";a;" + uuid.NewString() + ";\n", ";;" + id.String() + ";new\n"} {
		preview, err := f.run(header+row+suffix, "2026-12", true)
		if err != nil || !preview.HasConflicts || preview.Lines[0].Status != "review" {
			t.Fatalf("prévia = %+v, erro = %v", preview, err)
		}
		_, err = f.run(header+row+suffix, "2026-12", false)
		requireImportField(t, err, "lines[2]")
	}
	preview, err := f.run(header+row+";;;new\n", "2026-12", true)
	if err != nil || preview.HasConflicts || preview.Lines[0].Status != "new" || len(preview.Lines[0].Candidates) != 1 {
		t.Fatalf("prévia de compra distinta = %+v, erro = %v", preview, err)
	}
	_, err = f.run(header+row+";;;new\n", "2026-12", false)
	if err != nil || len(f.transactions.created) != 2 {
		t.Fatalf("criação distinta: %v", err)
	}
}

func TestCreditCardImportOwnershipAndErrors(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*importTestFixture)
		field  string
	}{
		{"cartão alheio", func(f *importTestFixture) { f.cards.card.UserID = uuid.New() }, "credit_card_id"},
		{"cartão inexistente", func(f *importTestFixture) { f.cardID = uuid.New() }, "credit_card_id"},
		{"categoria alheia", func(f *importTestFixture) { f.categories.category.UserID = uuid.New() }, "category_id"},
		{"categoria inexistente", func(f *importTestFixture) { f.categoryID = uuid.New() }, "category_id"},
		{"categoria de receita", func(f *importTestFixture) { f.categories.category.Type = string(models.IncomeTransaction) }, "category_id"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newImportTestFixture()
			tt.change(f)
			_, err := f.run(importTestHeader+importTestRow, "2026-12", false)
			requireImportField(t, err, tt.field)
			if f.transactions.calls != 0 {
				t.Fatal("houve gravação sem propriedade válida")
			}
		})
	}
	t.Run("erro da gravação é propagado", func(t *testing.T) {
		f := newImportTestFixture()
		failure := errors.New("falha no banco")
		f.transactions.err = failure
		_, err := f.run(importTestHeader+importTestRow, "2026-12", false)
		if !errors.Is(err, failure) || f.transactions.calls != 1 || len(f.transactions.created) != 0 {
			t.Fatalf("erro = %v, chamadas = %d, gravados = %d", err, f.transactions.calls, len(f.transactions.created))
		}
	})
	t.Run("erro de leitura é propagado", func(t *testing.T) {
		f := newImportTestFixture()
		failure := errors.New("falha na leitura")
		_, err := f.service.ImportCreditCardCSV(context.Background(), f.userID, f.cardID, f.categoryID, "2026-12", io.MultiReader(strings.NewReader(importTestHeader+importTestRow), importErrorReader{failure}), false)
		if !errors.Is(err, failure) || f.transactions.calls != 0 {
			t.Fatalf("erro = %v, chamadas = %d", err, f.transactions.calls)
		}
	})
}

type importErrorReader struct{ err error }

func (r importErrorReader) Read([]byte) (int, error) { return 0, r.err }
