package services

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
)

const maxCreditCardImportRows = 500

var creditCardCSVHeader = [...]string{
	"purchase_date", "description", "installment", "total_installments", "amount", "purchase_total_amount", "purchase_reference", "purchase_id", "transaction_id", "action",
}

// Os dados de categoria e cartão são iguais para todo o lote. Os adaptadores
// mantêm as validações de prepare sem consultar novamente a cada linha.
type importCategoryFinder struct {
	categoryFinder
	loaded   bool
	category models.Category
	err      error
}

func (f *importCategoryFinder) FindByIDAndUser(ctx context.Context, id, userID uuid.UUID) (models.Category, error) {
	if !f.loaded {
		f.category, f.err = f.categoryFinder.FindByIDAndUser(ctx, id, userID)
		f.loaded = true
	}
	return f.category, f.err
}

type importCardFinder struct {
	creditCardFinder
	loaded bool
	card   models.CreditCard
	err    error
}

func (f *importCardFinder) FindByID(ctx context.Context, id, userID uuid.UUID) (models.CreditCard, error) {
	if !f.loaded {
		f.card, f.err = f.creditCardFinder.FindByID(ctx, id, userID)
		f.loaded = true
	}
	return f.card, f.err
}

// ImportCreditCardCSV prepara todas as linhas antes de gravar o lote inteiro.
// A referência identifica a fatura, não uma compra nem uma chave de deduplicação.
func (s *TransactionService) ImportCreditCardCSV(ctx context.Context, userID, cardID, categoryID uuid.UUID, invoiceMonth string, csvData io.Reader, dryRun bool) (models.CreditCardImportResult, error) {
	var empty models.CreditCardImportResult
	month, err := time.Parse("2006-01", invoiceMonth)
	if err != nil || month.Year() < 1 || month.Format("2006-01") != invoiceMonth {
		return empty, importValidation("invoice_month", "informe o mês da fatura no formato YYYY-MM")
	}

	r := csv.NewReader(csvData)
	r.Comma = ';'
	r.FieldsPerRecord = -1
	r.ReuseRecord = true
	header, err := r.Read()
	if errors.Is(err, io.EOF) {
		return empty, importValidation("csv", "o arquivo está vazio")
	}
	if err != nil {
		return empty, importCSVReadError(err)
	}
	if len(header) < 7 || len(header) > len(creditCardCSVHeader) {
		return empty, importValidation("csv", "cabeçalho CSV inválido")
	}
	for i, field := range header {
		if field != creditCardCSVHeader[i] {
			return empty, importValidation("csv", "cabeçalho CSV inválido; use UTF-8 e os nomes esperados")
		}
	}

	cached := &TransactionService{
		categories: &importCategoryFinder{categoryFinder: s.categories},
		cards:      &importCardFinder{creditCardFinder: s.cards},
	}
	result := models.CreditCardImportResult{DryRun: dryRun, Transactions: make([]models.Transaction, 0), Lines: make([]models.CreditCardImportLine, 0)}
	rows := make([]importRow, 0)
	now := time.Now().UTC()
	for {
		record, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return empty, importCSVReadError(err)
		}
		line, _ := r.FieldPos(0)
		if len(rows) == maxCreditCardImportRows {
			return empty, importValidation(fmt.Sprintf("lines[%d]", line), fmt.Sprintf("o arquivo deve conter no máximo %d linhas de dados", maxCreditCardImportRows))
		}
		if len(record) != len(header) {
			return empty, importValidation(fmt.Sprintf("lines[%d]", line), "número de campos inválido")
		}
		for i := range record {
			if !utf8.ValidString(record[i]) {
				return empty, importLineValidation(line, creditCardCSVHeader[i], "o arquivo deve usar UTF-8 válido")
			}
			if strings.ContainsRune(record[i], '\x00') {
				return empty, importLineValidation(line, creditCardCSVHeader[i], "o campo não pode conter caractere nulo")
			}
			record[i] = strings.TrimSpace(record[i])
		}

		var purchaseID, action string
		var transactionID *uuid.UUID
		if len(record) >= 8 {
			purchaseID = record[7]
			if utf8.RuneCountInString(purchaseID) > 128 {
				return empty, importLineValidation(line, "purchase_id", "a identidade deve ter no máximo 128 caracteres")
			}
		}
		if len(record) >= 9 && record[8] != "" {
			id, err := uuid.Parse(record[8])
			if err != nil || id == uuid.Nil {
				return empty, importLineValidation(line, "transaction_id", "informe um UUID válido")
			}
			transactionID = &id
		}
		if len(record) >= 10 {
			action = record[9]
			if action != "" && action != "new" {
				return empty, importLineValidation(line, "action", "use action vazia ou new")
			}
		}

		purchaseDate, err := time.Parse("2006-01-02", record[0])
		if err != nil || purchaseDate.Year() < 1 || purchaseDate.Format("2006-01-02") != record[0] {
			return empty, importLineValidation(line, "purchase_date", "informe uma data válida no formato YYYY-MM-DD")
		}
		if record[1] == "" {
			return empty, importLineValidation(line, "description", "a descrição é obrigatória")
		}
		installment, ok := importPositiveInt(record[2])
		if !ok || installment > maxInstallments {
			return empty, importLineValidation(line, "installment", fmt.Sprintf("informe uma parcela entre 1 e %d", maxInstallments))
		}
		count, ok := importPositiveInt(record[3])
		if !ok || count > maxInstallments {
			return empty, importLineValidation(line, "total_installments", fmt.Sprintf("informe a quantidade de parcelas entre 1 e %d", maxInstallments))
		}
		if installment > count {
			return empty, importLineValidation(line, "installment", "a parcela não pode superar o total de parcelas")
		}
		amount, ok := importCents(record[4])
		if !ok || amount <= 0 {
			return empty, importLineValidation(line, "amount", "informe um valor positivo em reais, com até duas casas decimais separadas por vírgula")
		}
		total := amount
		if record[5] != "" {
			total, ok = importCents(record[5])
			if !ok || total <= 0 {
				return empty, importLineValidation(line, "purchase_total_amount", "informe um valor total positivo em reais, com até duas casas decimais separadas por vírgula")
			}
		} else if count > 1 {
			return empty, importLineValidation(line, "purchase_total_amount", "o valor total é obrigatório para compras parceladas")
		}
		if record[6] != "" && record[6] != invoiceMonth {
			return empty, importLineValidation(line, "purchase_reference", "a referência deve corresponder ao mês da fatura informado")
		}
		firstMonth := month.AddDate(0, 1-installment, 0)
		lastMonth := firstMonth.AddDate(0, count-1, 0)
		if firstMonth.Year() < 1 || lastMonth.Year() > 9999 {
			return empty, importLineValidation(line, "installment", "o cronograma de parcelas deve estar entre os anos 0001 e 9999")
		}
		transaction := newTransaction(userID, models.TransactionInput{
			CategoryID:       categoryID,
			CreditCardID:     &cardID,
			InvoiceMonth:     firstMonth.Format("2006-01"),
			Type:             models.ExpenseTransaction,
			AmountCents:      total,
			Description:      record[1],
			PaymentMethod:    models.CreditCardPayment,
			TransactionDate:  purchaseDate.Add(12 * time.Hour),
			InstallmentCount: count,
		})
		transaction.ID = uuid.New()
		transaction.CreatedAt = now
		if err := cached.prepare(ctx, &transaction, nil); err != nil {
			var validation *ValidationError
			if errors.As(err, &validation) {
				for i := range validation.Fields {
					switch validation.Fields[i].Field {
					case "category_id":
						validation.Fields[i].Message = "categoria não encontrada ou incompatível com despesa"
					case "credit_card_id":
						validation.Fields[i].Message = "cartão não encontrado"
					}
				}
			}
			return empty, err
		}
		rows = append(rows, importRow{line: line, action: action, lookup: models.CreditCardImportLookup{Transaction: transaction, Installment: installment, AmountCents: amount, PurchaseID: purchaseID, TransactionID: transactionID}})
	}
	if len(rows) == 0 {
		return empty, importValidation("csv", "o arquivo não contém linhas de dados")
	}
	lookups := make([]models.CreditCardImportLookup, len(rows))
	for i := range rows {
		lookups[i] = rows[i].lookup
	}
	err = s.transactions.ReconcileCreditCardImport(ctx, userID, cardID, dryRun, lookups, func(matches [][]models.CreditCardImportMatch) ([]models.CreditCardImportWrite, error) {
		return reconcileImportRows(rows, matches, &result)
	})
	if errors.Is(err, repositories.ErrNotFound) {
		return empty, importValidation("credit_card_id", "cartão não encontrado")
	}
	if err != nil {
		return empty, err
	}
	return result, nil
}

type importRow struct {
	line   int
	action string
	lookup models.CreditCardImportLookup
}

// importMatches compara a data civil e a parcela efetivamente informada, sem
// alterar o cronograma, a categoria ou os pagamentos do lançamento existente.
func importMatches(lookup models.CreditCardImportLookup, t models.Transaction) bool {
	want := lookup.Transaction
	if t.UserID != want.UserID || t.CreditCardID == nil || want.CreditCardID == nil || *t.CreditCardID != *want.CreditCardID ||
		t.Type != models.ExpenseTransaction || t.PaymentMethod != models.CreditCardPayment ||
		t.TransactionDate.In(financeLocation).Format("2006-01-02") != want.TransactionDate.Format("2006-01-02") ||
		t.Description != want.Description || t.AmountCents != want.AmountCents || t.InstallmentCount != want.InstallmentCount {
		return false
	}
	inst, ok := findInstallment(t.Installments, lookup.Installment)
	return ok && inst.InvoiceMonth == want.Installments[lookup.Installment-1].InvoiceMonth
}

// importInstallmentKey identifica uma parcela de um lançamento dentro do lote de importação.
type importInstallmentKey struct {
	transactionID uuid.UUID
	number        int
}

var (
	errImportPaidAmount        = errors.New("a parcela já foi paga com outro valor")
	errImportNoFreeInstallment = errors.New("não há outra parcela em aberto para absorver a diferença do valor informado")
	errImportNonPositive       = errors.New("a diferença do valor informado tornaria outra parcela não positiva")
)

// applyImportAmount fixa na parcela number o valor informado pelo banco, marcando-a como importada.
// A diferença em relação ao valor atual sai da última parcela em aberto e não importada, mantendo a soma
// igual ao total. changed é false quando a parcela já está fixada com esse valor.
func applyImportAmount(t models.Transaction, number int, cents int64) (models.Transaction, bool, error) {
	inst := t.Installments[number-1]
	if inst.PaidDate != nil {
		if inst.AmountCents != cents {
			return t, false, errImportPaidAmount
		}
		return t, false, nil
	}
	if inst.Imported && inst.AmountCents == cents {
		return t, false, nil
	}
	installments := slices.Clone(t.Installments)
	diff := inst.AmountCents - cents
	installments[number-1].AmountCents = cents
	installments[number-1].Imported = true
	if diff != 0 {
		absorber := -1
		for i := len(installments) - 1; i >= 0; i-- {
			if i != number-1 && installments[i].PaidDate == nil && !installments[i].Imported {
				absorber = i
				break
			}
		}
		if absorber < 0 {
			return t, false, errImportNoFreeInstallment
		}
		if installments[absorber].AmountCents+diff <= 0 {
			return t, false, errImportNonPositive
		}
		installments[absorber].AmountCents += diff
	}
	t.Installments = installments
	return t, true, nil
}

func importSameLine(a, b models.CreditCardImportLookup) bool {
	x, y := a.Transaction, b.Transaction
	return x.TransactionDate.Format("2006-01-02") == y.TransactionDate.Format("2006-01-02") &&
		x.Description == y.Description && x.AmountCents == y.AmountCents && x.InstallmentCount == y.InstallmentCount &&
		a.Installment == b.Installment && a.AmountCents == b.AmountCents &&
		x.Installments[a.Installment-1].InvoiceMonth == y.Installments[b.Installment-1].InvoiceMonth
}

func reconcileImportRows(rows []importRow, matches [][]models.CreditCardImportMatch, result *models.CreditCardImportResult) ([]models.CreditCardImportWrite, error) {
	byPurchase := make(map[string]models.Transaction)
	byTransaction := make(map[uuid.UUID]string)
	for _, group := range matches {
		for _, match := range group {
			if match.PurchaseID != "" {
				byPurchase[match.PurchaseID] = match.Transaction
				byTransaction[match.Transaction.ID] = match.PurchaseID
			}
		}
	}

	// Identidades diferentes ou action=new distinguem compras genuinamente iguais.
	ambiguous := make([]bool, len(rows))
	for i := range rows {
		for j := range i {
			a, b := rows[i], rows[j]
			if a.action == "new" || b.action == "new" || a.lookup.TransactionID != nil || b.lookup.TransactionID != nil || !importSameLine(a.lookup, b.lookup) {
				continue
			}
			if a.lookup.PurchaseID == "" || b.lookup.PurchaseID == "" {
				ambiguous[i], ambiguous[j] = true, true
			}
		}
	}

	fixed := make(map[importInstallmentKey]int64)
	writes := make([]models.CreditCardImportWrite, 0, len(rows))
	var fields []FieldError
	for i, row := range rows {
		lookup := row.lookup
		line := models.CreditCardImportLine{Line: row.line, Status: "new", Candidates: make([]uuid.UUID, 0)}
		transaction := lookup.Transaction
		for _, match := range matches[i] {
			if importMatches(lookup, match.Transaction) {
				line.Candidates = append(line.Candidates, match.Transaction.ID)
			}
		}
		var chosen *models.Transaction
		if lookup.PurchaseID != "" {
			if found, ok := byPurchase[lookup.PurchaseID]; ok {
				chosen = &found
			}
		}
		var explicit *models.Transaction
		if lookup.TransactionID != nil {
			for _, match := range matches[i] {
				if match.Transaction.ID == *lookup.TransactionID {
					found := match.Transaction
					explicit = &found
					break
				}
			}
		}
		conflict := func(message string) {
			line.Status = "review"
			line.Message = message
		}
		switch {
		case row.action == "new" && lookup.TransactionID != nil:
			conflict("action=new não pode ser usado com transaction_id")
		case ambiguous[i]:
			conflict("há linhas indistinguíveis no lote; use purchase_id distintos, transaction_id ou action=new para confirmar compras distintas")
		case row.action == "new" && chosen != nil:
			conflict("purchase_id já está vinculado; action=new não pode criar outra compra")
		case lookup.TransactionID != nil && explicit == nil:
			conflict("transaction_id não corresponde a um lançamento deste cartão")
		case chosen != nil && explicit != nil && chosen.ID != explicit.ID:
			conflict("purchase_id e transaction_id apontam para compras diferentes")
		case explicit != nil && lookup.PurchaseID != "" && byTransaction[explicit.ID] != "" && byTransaction[explicit.ID] != lookup.PurchaseID:
			conflict("o lançamento já está vinculado a outro purchase_id")
		default:
			if explicit != nil {
				chosen = explicit
			}
			if chosen != nil {
				key := importInstallmentKey{chosen.ID, lookup.Installment}
				cents, seen := fixed[key]
				if !importMatches(lookup, *chosen) {
					conflict("os dados da compra ou da parcela não coincidem com o lançamento vinculado")
				} else if seen && cents != lookup.AmountCents {
					conflict("a mesma parcela aparece com valores diferentes no arquivo")
				} else if updated, changed, err := applyImportAmount(*chosen, lookup.Installment, lookup.AmountCents); err != nil {
					conflict(err.Error())
				} else {
					transaction = updated
					line.Status = "existing"
					id := chosen.ID
					line.TransactionID = &id
					link := lookup.PurchaseID != "" && byTransaction[id] == ""
					if changed || link {
						writes = append(writes, models.CreditCardImportWrite{Transaction: updated, PurchaseID: lookup.PurchaseID, Update: changed, Link: link})
					}
					fixed[key] = lookup.AmountCents
					if link {
						byPurchase[lookup.PurchaseID] = updated
						byTransaction[id] = lookup.PurchaseID
					}
				}
			} else if len(line.Candidates) > 0 && row.action != "new" {
				conflict("escolha uma candidata com transaction_id ou use action=new para criar uma compra distinta")
			} else if created, _, err := applyImportAmount(transaction, lookup.Installment, lookup.AmountCents); err != nil {
				conflict(err.Error())
			} else {
				transaction = created
				writes = append(writes, models.CreditCardImportWrite{Transaction: transaction, PurchaseID: lookup.PurchaseID, Create: true, Link: lookup.PurchaseID != ""})
				fixed[importInstallmentKey{transaction.ID, lookup.Installment}] = lookup.AmountCents
				if lookup.PurchaseID != "" {
					byPurchase[lookup.PurchaseID] = transaction
					byTransaction[transaction.ID] = lookup.PurchaseID
				}
			}
		}
		if line.Status == "review" {
			result.HasConflicts = true
			fields = append(fields, FieldError{Field: fmt.Sprintf("lines[%d]", row.line), Message: line.Message})
		}
		result.Lines = append(result.Lines, line)
		result.Transactions = append(result.Transactions, transaction)
	}
	if len(fields) != 0 && !result.DryRun {
		return nil, &ValidationError{Fields: fields}
	}
	return writes, nil
}

func importValidation(field, message string) error {
	return &ValidationError{Fields: []FieldError{{Field: field, Message: message}}}
}

func importLineValidation(line int, field, message string) error {
	return importValidation(fmt.Sprintf("lines[%d].%s", line, field), message)
}

func importCSVReadError(err error) error {
	var parseErr *csv.ParseError
	if errors.As(err, &parseErr) {
		if errors.Is(parseErr.Err, csv.ErrBareQuote) || errors.Is(parseErr.Err, csv.ErrQuote) || errors.Is(parseErr.Err, csv.ErrFieldCount) {
			return importValidation(fmt.Sprintf("lines[%d]", parseErr.Line), "linha CSV inválida")
		}
	}
	return err
}

func importPositiveInt(value string) (int, bool) {
	if value == "" {
		return 0, false
	}
	for _, c := range value {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(value)
	return n, err == nil && n > 0
}

// importCents converte somente dígitos e vírgula decimal, sem usar ponto flutuante.
func importCents(value string) (int64, bool) {
	whole, fraction, hasComma := strings.Cut(value, ",")
	if whole == "" || (hasComma && (len(fraction) == 0 || len(fraction) > 2)) {
		return 0, false
	}
	for _, part := range []string{whole, fraction} {
		for _, c := range part {
			if c < '0' || c > '9' {
				return 0, false
			}
		}
	}
	if len(fraction) == 0 {
		fraction = "00"
	} else if len(fraction) == 1 {
		fraction += "0"
	}
	cents, err := strconv.ParseInt(whole+fraction, 10, 64)
	return cents, err == nil
}
