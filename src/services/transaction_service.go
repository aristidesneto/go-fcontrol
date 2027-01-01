package services

import (
	"context"
	"errors"
	"fmt"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
)

// maxInstallments limita o número de parcelas geradas por lançamento (30 anos).
const maxInstallments = 360

var (
	ErrInvalidID           = errors.New("invalid id")
	ErrTransactionNotFound = errors.New("transaction not found")
	ErrInstallmentNotFound = errors.New("installment not found")
	ErrTransactionInUse    = errors.New("transaction has refunds")
)

type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	return "validation failed"
}

type TransactionFilter struct {
	UserID     uuid.UUID
	CategoryID string
	Type       string // "expense" (padrão), "income" ou "all"
	Month      string // YYYY-MM; vazio usa o mês atual
	Name       string // busca parcial, sem diferenciar maiúsculas, em description
}

// transactionStore é o que o service precisa do repositório de lançamentos.
type transactionStore interface {
	ListTransactions(ctx context.Context, q repositories.TransactionQuery) ([]models.Transaction, error)
	FindTransactionByID(ctx context.Context, id, userID uuid.UUID) (models.Transaction, error)
	CreateTransactions(ctx context.Context, ts []models.Transaction) error
	CreateRefund(ctx context.Context, originalID, userID uuid.UUID, refund models.Transaction) error
	ReconcileCreditCardImport(ctx context.Context, userID, cardID uuid.UUID, dryRun bool, lookups []models.CreditCardImportLookup, resolve func([][]models.CreditCardImportMatch) ([]models.CreditCardImportWrite, error)) error
	ReplaceTransaction(ctx context.Context, t models.Transaction) error
	SetInstallmentPaid(ctx context.Context, transactionID, userID uuid.UUID, number int, paid *time.Time) error
	DeleteTransaction(ctx context.Context, id, userID uuid.UUID) error
	DeleteRecurrence(ctx context.Context, recurrenceID, userID uuid.UUID, from *time.Time) error
}

// categoryFinder é o que o service precisa do repositório de categorias.
type categoryFinder interface {
	FindByIDAndUser(ctx context.Context, id, userID uuid.UUID) (models.Category, error)
}

// creditCardFinder é o que o service precisa do repositório de cartões.
type creditCardFinder interface {
	FindByID(ctx context.Context, id, userID uuid.UUID) (models.CreditCard, error)
	SetInvoicePaid(ctx context.Context, userID, cardID uuid.UUID, invoiceMonth string, paid *time.Time) (int64, error)
}

// financeLocation define o fuso usado para determinar o mês.
var financeLocation *time.Location

func init() {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		panic(err)
	}
	financeLocation = loc
}

// monthRange devolve o intervalo [início, fim) do mês em YYYY-MM, ou do mês de now quando month é vazio.
func monthRange(month string, now time.Time) (time.Time, time.Time, error) {
	if month == "" {
		month = now.In(financeLocation).Format("2006-01")
	}
	start, err := time.ParseInLocation("2006-01", month, financeLocation)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return start, start.AddDate(0, 1, 0), nil
}

type TransactionService struct {
	transactions transactionStore
	categories   categoryFinder
	cards        creditCardFinder
}

func NewTransactionService(transactions transactionStore, categories categoryFinder, cards creditCardFinder) *TransactionService {
	return &TransactionService{transactions: transactions, categories: categories, cards: cards}
}

func (s *TransactionService) GetTransactions(ctx context.Context, f TransactionFilter) ([]models.Transaction, error) {
	var fields []FieldError
	add := func(field, msg string) {
		fields = append(fields, FieldError{Field: field, Message: msg})
	}

	q := repositories.TransactionQuery{UserID: f.UserID, Name: strings.TrimSpace(f.Name)}
	if f.CategoryID != "" {
		id, err := parseID("category_id", f.CategoryID)
		if err != nil {
			return nil, err
		}
		q.CategoryID = &id
	}

	start, end, err := monthRange(f.Month, time.Now())
	if err != nil {
		add("month", "month must be in format YYYY-MM")
	} else {
		q.Month = start.Format("2006-01")
		q.Start = start
		q.End = end
	}

	switch f.Type {
	case "", string(models.ExpenseTransaction):
		q.Type = string(models.ExpenseTransaction)
	case string(models.IncomeTransaction):
		q.Type = string(models.IncomeTransaction)
	case "all":
	default:
		add("type", "type must be expense, income or all")
	}

	if len(fields) > 0 {
		return nil, &ValidationError{Fields: fields}
	}
	return s.transactions.ListTransactions(ctx, q)
}

func (s *TransactionService) GetTransactionByID(ctx context.Context, userID uuid.UUID, id string) (models.Transaction, error) {
	oid, err := parseID("id", id)
	if err != nil {
		return models.Transaction{}, err
	}

	transaction, err := s.transactions.FindTransactionByID(ctx, oid, userID)
	return transaction, mapTransactionNotFound(err)
}

func (s *TransactionService) CreateTransaction(ctx context.Context, userID uuid.UUID, in models.TransactionInput) (models.Transaction, error) {
	first := newTransaction(userID, in)
	if err := s.validateTransaction(ctx, first); err != nil {
		return models.Transaction{}, err
	}
	if first.IsRecurring && first.InvoiceMonth != "" {
		return models.Transaction{}, &ValidationError{Fields: []FieldError{{Field: "invoice_month", Message: "invoice_month is not allowed with recurring transactions"}}}
	}

	now := time.Now().UTC()
	dates := []time.Time{first.TransactionDate}
	var seriesID *uuid.UUID
	if first.IsRecurring {
		dates = recurrenceDates(first.TransactionDate, first.RecurrenceEnd)
		id := uuid.New()
		seriesID = &id
	}

	ts := make([]models.Transaction, len(dates))
	for i, date := range dates {
		t := first
		t.ID = uuid.New()
		t.CreatedAt = now
		t.RecurrenceID = seriesID
		t.TransactionDate = date
		if i > 0 {
			t.DueDate = addMonthsEndOfMonth(first.DueDate, i)
		}
		if err := s.finish(ctx, &t, nil); err != nil {
			return models.Transaction{}, err
		}
		ts[i] = t
	}
	if err := s.transactions.CreateTransactions(ctx, ts); err != nil {
		return models.Transaction{}, err
	}
	return ts[0], nil
}

// maxRecurrenceOccurrences limita a série a 60 ocorrências mensais, incluindo a primeira.
const maxRecurrenceOccurrences = 60

// recurrenceDates devolve a data de cada ocorrência mensal a partir de start, até end (inclusive)
// e no máximo maxRecurrenceOccurrences. Sem end, vale o teto. Cada data é calculada a partir de start,
// então um dia 31 volta a 31 nos meses que o comportam.
func recurrenceDates(start time.Time, end *time.Time) []time.Time {
	dates := make([]time.Time, 0, maxRecurrenceOccurrences)
	for i := range maxRecurrenceOccurrences {
		date := addMonthsEndOfMonth(start, i)
		if end != nil && date.After(*end) {
			break
		}
		dates = append(dates, date)
	}
	return dates
}

// UpdateTransaction substitui o lançamento inteiro (PUT). O pagamento das parcelas
// é preservado pelo número da parcela, mesmo quando a quantidade muda.
func (s *TransactionService) UpdateTransaction(ctx context.Context, userID uuid.UUID, id string, in models.TransactionInput) (models.Transaction, error) {
	oid, err := parseID("id", id)
	if err != nil {
		return models.Transaction{}, err
	}

	existing, err := s.transactions.FindTransactionByID(ctx, oid, userID)
	if err != nil {
		return models.Transaction{}, mapTransactionNotFound(err)
	}

	if existing.RefundOfID != nil {
		return models.Transaction{}, &ValidationError{Fields: []FieldError{{Field: "id", Message: "refunds cannot be edited"}}}
	}
	if in.Type != existing.Type {
		return models.Transaction{}, &ValidationError{Fields: []FieldError{{Field: "type", Message: "type cannot be changed on update"}}}
	}

	if in.IsRecurring != existing.IsRecurring {
		return models.Transaction{}, &ValidationError{Fields: []FieldError{{Field: "is_recurring", Message: "is_recurring cannot be changed on update"}}}
	}
	if existing.RefundedCents > 0 && in.AmountCents != existing.AmountCents {
		return models.Transaction{}, &ValidationError{Fields: []FieldError{{Field: "amount_cents", Message: "amount cannot be changed while the transaction has refunds"}}}
	}

	t := newTransaction(userID, in)
	t.ID = oid
	t.CreatedAt = existing.CreatedAt
	t.RecurrenceID = existing.RecurrenceID
	t.RefundedCents = existing.RefundedCents
	now := time.Now().UTC()
	t.UpdatedAt = &now

	if err := s.prepare(ctx, &t, existing.Installments); err != nil {
		return models.Transaction{}, err
	}
	if err := s.transactions.ReplaceTransaction(ctx, t); err != nil {
		return models.Transaction{}, mapRefundLimit(mapTransactionNotFound(err))
	}
	return t, nil
}

// RefundTransaction registra um estorno da despesa id. O estorno é um lançamento próprio, ligado à compra
// por refund_of_id: a compra e as faturas anteriores não mudam. Categoria, cartão e forma de pagamento vêm da compra.
func (s *TransactionService) RefundTransaction(ctx context.Context, userID uuid.UUID, id string, in models.RefundInput) (models.Transaction, error) {
	oid, err := parseID("id", id)
	if err != nil {
		return models.Transaction{}, err
	}

	original, err := s.transactions.FindTransactionByID(ctx, oid, userID)
	if err != nil {
		return models.Transaction{}, mapTransactionNotFound(err)
	}
	if original.Type != models.ExpenseTransaction || original.RefundOfID != nil {
		return models.Transaction{}, &ValidationError{Fields: []FieldError{{Field: "type", Message: "only expense transactions can be refunded"}}}
	}
	if original.IsRecurring || original.RecurrenceID != nil {
		return models.Transaction{}, &ValidationError{Fields: []FieldError{{Field: "is_recurring", Message: "recurring transactions cannot be refunded"}}}
	}

	refund := models.Transaction{
		ID:               uuid.New(),
		UserID:           userID,
		CategoryID:       original.CategoryID,
		CreditCardID:     original.CreditCardID,
		InvoiceMonth:     in.InvoiceMonth,
		Type:             models.RefundTransaction,
		PaymentMethod:    original.PaymentMethod,
		AmountCents:      in.AmountCents,
		Description:      strings.TrimSpace(in.Description),
		Notes:            in.Notes,
		TransactionDate:  in.TransactionDate,
		DueDate:          in.DueDate,
		InstallmentCount: in.InstallmentCount,
		RefundOfID:       &oid,
		CreatedAt:        time.Now().UTC(),
	}
	if err := s.prepare(ctx, &refund, nil); err != nil {
		return models.Transaction{}, err
	}
	if err := s.transactions.CreateRefund(ctx, oid, userID, refund); err != nil {
		return models.Transaction{}, mapRefundLimit(mapTransactionNotFound(err))
	}
	return refund, nil
}

// SetInstallmentPaid define ou remove (paid nulo) o pagamento de uma parcela. Com cartão, o pagamento vale
// para a fatura: todas as parcelas do mesmo cartão e invoice_month, de qualquer lançamento do usuário.
// Retorna o lançamento após a alteração.
func (s *TransactionService) SetInstallmentPaid(ctx context.Context, userID uuid.UUID, id string, number int, paid *time.Time) (models.Transaction, error) {
	oid, err := parseID("id", id)
	if err != nil {
		return models.Transaction{}, err
	}

	existing, err := s.transactions.FindTransactionByID(ctx, oid, userID)
	if err != nil {
		return models.Transaction{}, mapTransactionNotFound(err)
	}
	inst, ok := findInstallment(existing.Installments, number)
	if !ok {
		return models.Transaction{}, ErrInstallmentNotFound
	}

	if existing.CreditCardID != nil {
		_, err = s.cards.SetInvoicePaid(ctx, userID, *existing.CreditCardID, inst.InvoiceMonth, paid)
	} else {
		err = s.transactions.SetInstallmentPaid(ctx, oid, userID, number, paid)
	}
	if err != nil {
		return models.Transaction{}, mapTransactionNotFound(err)
	}

	updated, err := s.transactions.FindTransactionByID(ctx, oid, userID)
	if err != nil {
		return models.Transaction{}, mapTransactionNotFound(err)
	}
	return updated, nil
}

func findInstallment(installments []models.Installment, number int) (models.Installment, bool) {
	for _, inst := range installments {
		if inst.Number == number {
			return inst, true
		}
	}
	return models.Installment{}, false
}

// DeleteScope define quais lançamentos de uma série recorrente são removidos.
type DeleteScope string

const (
	DeleteOne    DeleteScope = "one"    // só este lançamento
	DeleteFuture DeleteScope = "future" // este e os da série com data igual ou posterior
	DeleteAll    DeleteScope = "all"    // a série inteira, passado e futuro
)

func (s *TransactionService) DeleteTransaction(ctx context.Context, userID uuid.UUID, id string, scope DeleteScope) error {
	oid, err := parseID("id", id)
	if err != nil {
		return err
	}
	if scope == DeleteOne {
		return mapTransactionDelete(s.transactions.DeleteTransaction(ctx, oid, userID))
	}
	if scope != DeleteFuture && scope != DeleteAll {
		return &ValidationError{Fields: []FieldError{{Field: "scope", Message: "scope must be one, future or all"}}}
	}

	existing, err := s.transactions.FindTransactionByID(ctx, oid, userID)
	if err != nil {
		return mapTransactionNotFound(err)
	}
	if existing.RecurrenceID == nil {
		return &ValidationError{Fields: []FieldError{{Field: "scope", Message: "scope requires a recurring transaction"}}}
	}
	var from *time.Time
	if scope == DeleteFuture {
		from = &existing.TransactionDate
	}
	return s.transactions.DeleteRecurrence(ctx, *existing.RecurrenceID, userID, from)
}

func newTransaction(userID uuid.UUID, in models.TransactionInput) models.Transaction {
	return models.Transaction{
		UserID:           userID,
		CategoryID:       in.CategoryID,
		CreditCardID:     in.CreditCardID,
		InvoiceMonth:     in.InvoiceMonth,
		Type:             in.Type,
		AmountCents:      in.AmountCents,
		Description:      strings.TrimSpace(in.Description),
		Notes:            in.Notes,
		PaymentMethod:    in.PaymentMethod,
		TransactionDate:  in.TransactionDate,
		DueDate:          in.DueDate,
		IsRecurring:      in.IsRecurring,
		RecurrenceEnd:    in.RecurrenceEnd,
		InstallmentCount: in.InstallmentCount,
	}
}

// prepare valida e, em seguida, define fatura/vencimento e parcelas antes de persistir.
func (s *TransactionService) prepare(ctx context.Context, t *models.Transaction, previous []models.Installment) error {
	if err := s.validateTransaction(ctx, *t); err != nil {
		return err
	}
	return s.finish(ctx, t, previous)
}

// finish define fatura/vencimento e gera as parcelas; a validação já foi feita.
func (s *TransactionService) finish(ctx context.Context, t *models.Transaction, previous []models.Installment) error {
	inv, err := s.applyCreditCard(ctx, t)
	if err != nil {
		return err
	}
	t.DueDate = normalizeFinancialDate(t.DueDate)
	t.Installments = buildSchedule(*t, inv, previous)
	t.InstallmentCount = normalizeInstallmentCount(t.InstallmentCount)
	return nil
}

func (s *TransactionService) validateTransaction(ctx context.Context, t models.Transaction) error {
	var fields []FieldError
	add := func(field, message string) {
		fields = append(fields, FieldError{Field: field, Message: message})
	}

	switch {
	case t.Type == models.RefundTransaction && t.RefundOfID == nil:
		add("type", "type refund is only allowed through POST /transaction/:id/refunds")
	case t.Type != models.IncomeTransaction && t.Type != models.ExpenseTransaction && t.Type != models.RefundTransaction:
		add("type", "type must be income or expense")
	}
	if t.AmountCents <= 0 {
		add("amount_cents", "amount_cents must be greater than zero")
	}
	if !isValidPaymentMethod(t.PaymentMethod) {
		add("payment_method", "payment_method is invalid")
	}
	if t.TransactionDate.IsZero() {
		add("transaction_date", "transaction_date is required")
	}
	if t.DueDate.IsZero() && t.PaymentMethod != models.CreditCardPayment {
		add("due_date", "due_date is required")
	}
	if t.InstallmentCount < 0 || t.InstallmentCount > maxInstallments {
		add("installment_count", fmt.Sprintf("installment_count must be between 0 and %d", maxInstallments))
	}
	if t.InstallmentCount > 1 && t.PaymentMethod == models.CashPayment {
		add("installment_count", "cash payments cannot have installments")
	}
	if t.IsRecurring {
		if t.InstallmentCount > 1 {
			add("installment_count", "recurring transactions cannot have installments")
		}
		if t.RecurrenceEnd != nil && t.RecurrenceEnd.Before(t.TransactionDate) {
			add("recurrence_end", "recurrence_end must be on or after transaction_date")
		}
	} else if t.RecurrenceEnd != nil {
		add("recurrence_end", "recurrence_end is only allowed with is_recurring")
	}

	if t.CategoryID == uuid.Nil {
		add("category_id", "category_id is required")
	} else {
		category, err := s.categories.FindByIDAndUser(ctx, t.CategoryID, t.UserID)
		switch {
		case errors.Is(err, repositories.ErrNotFound):
			add("category_id", "category not found")
		case err != nil:
			return err
		case category.Type != categoryType(t.Type):
			add("category_id", "category type does not match transaction type")
		}
	}

	if t.PaymentMethod == models.CreditCardPayment {
		if t.CreditCardID == nil {
			add("credit_card_id", "credit_card_id is required for credit_card payments")
		}
	} else {
		if t.CreditCardID != nil {
			add("credit_card_id", "credit_card_id is only allowed with credit_card payment_method")
		}
		if t.InvoiceMonth != "" {
			add("invoice_month", "invoice_month is only allowed with credit_card payment_method")
		}
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// categoryType é o tipo de categoria aceito pelo lançamento: estorno usa categoria de despesa.
func categoryType(t models.TransactionType) string {
	if t == models.RefundTransaction {
		return string(models.ExpenseTransaction)
	}
	return string(t)
}

// cardInvoice é a fatura do lançamento com cartão: cartão e mês de vencimento da 1ª parcela.
type cardInvoice struct {
	card     models.CreditCard
	firstDue time.Time
}

// applyCreditCard define fatura e vencimento do lançamento com cartão.
// invoice_month (YYYY-MM) é o mês de vencimento da fatura e pode ser informado para lançamentos retroativos.
// Sem invoice_month, usa a fatura da data da compra. Sem cartão retorna nil.
func (s *TransactionService) applyCreditCard(ctx context.Context, t *models.Transaction) (*cardInvoice, error) {
	if t.PaymentMethod != models.CreditCardPayment {
		return nil, nil
	}

	card, err := s.cards.FindByID(ctx, *t.CreditCardID, t.UserID)
	if errors.Is(err, repositories.ErrNotFound) {
		return nil, &ValidationError{Fields: []FieldError{{Field: "credit_card_id", Message: "credit card not found"}}}
	}
	if err != nil {
		return nil, err
	}

	var firstDue time.Time
	if t.InvoiceMonth != "" {
		firstDue, err = time.Parse("2006-01", t.InvoiceMonth)
		if err != nil {
			return nil, &ValidationError{Fields: []FieldError{{Field: "invoice_month", Message: "invoice_month must be in YYYY-MM format"}}}
		}
	} else {
		firstDue = invoiceDueMonth(invoiceCloseMonth(t.TransactionDate, card.ClosingDay), card)
	}

	t.InvoiceMonth = firstDue.Format("2006-01")
	t.DueDate = dueDateIn(firstDue, card.DueDay)
	return &cardInvoice{card: card, firstDue: firstDue}, nil
}

// keptInstallments devolve as parcelas de previous cujo valor não é recalculado: pagas ou importadas.
// Só valem quando previous tem a mesma quantidade de parcelas e o mesmo total do novo cronograma;
// caso contrário nenhuma parcela é mantida e o valor é refeito.
func keptInstallments(total int64, count int, previous []models.Installment) map[int]models.Installment {
	if len(previous) != count {
		return nil
	}
	var sum int64
	for _, p := range previous {
		sum += p.AmountCents
	}
	if sum != total {
		return nil
	}
	kept := make(map[int]models.Installment)
	for _, p := range previous {
		if p.PaidDate != nil || p.Imported {
			kept[p.Number] = p
		}
	}
	return kept
}

// buildSchedule gera as parcelas de um lançamento. Sem parcelamento, a única parcela é a 1.
// Parcelas mantidas de previous (ver keptInstallments) conservam o valor; as demais dividem o restante
// em centavos, e a diferença de arredondamento vai para a última parcela recalculada.
// Com cartão (inv não nulo), cada parcela pertence à fatura do seu mês e vence no dia de vencimento do cartão.
func buildSchedule(t models.Transaction, inv *cardInvoice, previous []models.Installment) []models.Installment {
	count := max(t.InstallmentCount, 1)
	kept := keptInstallments(t.AmountCents, count, previous)

	var keptCents int64
	for _, k := range kept {
		keptCents += k.AmountCents
	}
	lastFree := -1
	for i := count - 1; i >= 0; i-- {
		if _, ok := kept[i+1]; !ok {
			lastFree = i
			break
		}
	}
	var baseCents, remainder int64
	if lastFree >= 0 {
		open := t.AmountCents - keptCents
		free := int64(count - len(kept))
		baseCents = open / free
		remainder = open - baseCents*free
	}

	paidByNumber := make(map[int]*time.Time, len(previous))
	for _, p := range previous {
		paidByNumber[p.Number] = p.PaidDate
	}
	installments := make([]models.Installment, count)
	for i := range installments {
		inst := models.Installment{
			Number:  i + 1,
			DueDate: addMonthsEndOfMonth(t.DueDate, i),
		}
		if k, ok := kept[inst.Number]; ok {
			inst.AmountCents = k.AmountCents
			inst.Imported = k.Imported
		} else {
			inst.AmountCents = baseCents
			if i == lastFree {
				inst.AmountCents += remainder
			}
		}
		if inv != nil {
			dueMonth := inv.firstDue.AddDate(0, i, 0)
			inst.InvoiceMonth = dueMonth.Format("2006-01")
			inst.DueDate = dueDateIn(dueMonth, inv.card.DueDay)
		}
		inst.PaidDate = paidByNumber[inst.Number]
		installments[i] = inst
	}

	return installments
}

// invoiceCloseMonth devolve o primeiro dia do mês em que a fatura fecha para uma compra na data informada.
// Compra no dia do fechamento entra na fatura seguinte. Dia de fechamento inexistente no mês usa o último dia.
func invoiceCloseMonth(purchase time.Time, closingDay int) time.Time {
	year, month, day := purchase.In(financeLocation).Date()
	if day >= min(closingDay, daysIn(year, month)) {
		month++
	}
	return time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
}

// invoiceDueMonth devolve o mês de vencimento da fatura que fecha em closeMonth.
// Vence no mesmo mês do fechamento quando due_day é maior que closing_day; senão no mês seguinte.
func invoiceDueMonth(closeMonth time.Time, card models.CreditCard) time.Time {
	if card.DueDay <= card.ClosingDay {
		return closeMonth.AddDate(0, 1, 0)
	}
	return closeMonth
}

// dueDateIn devolve o vencimento de due_day dentro do mês informado. Dia inexistente no mês usa o último dia.
func dueDateIn(month time.Time, dueDay int) time.Time {
	year, m, _ := month.Date()
	return time.Date(year, m, min(dueDay, daysIn(year, m)), 12, 0, 0, 0, time.UTC)
}

func daysIn(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func normalizeInstallmentCount(count int) int {
	if count <= 1 {
		return 1
	}
	return count
}

// normalizeFinancialDate preserva o dia civil no fuso financeiro e usa meio-dia UTC
// para que a data não mude ao atravessar fusos horários na persistência/API.
func normalizeFinancialDate(date time.Time) time.Time {
	year, month, day := date.In(financeLocation).Date()
	return time.Date(year, month, day, 12, 0, 0, 0, time.UTC)
}

func isValidPaymentMethod(m models.PaymentMethod) bool {
	switch m {
	case models.CashPayment, models.BankTransfer, models.CreditCardPayment, models.DebitCardPayment, models.PixPayment:
		return true
	}
	return false
}

func parseID(field, value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: %s", ErrInvalidID, field)
	}
	return id, nil
}

func mapTransactionNotFound(err error) error {
	if errors.Is(err, repositories.ErrNotFound) {
		return ErrTransactionNotFound
	}
	return err
}

// mapTransactionDelete traduz a exclusão de compra com estornos para ErrTransactionInUse.
func mapTransactionDelete(err error) error {
	if errors.Is(err, repositories.ErrInUse) {
		return ErrTransactionInUse
	}
	return mapTransactionNotFound(err)
}

// mapRefundLimit traduz estorno acima do valor da compra para erro de campo.
func mapRefundLimit(err error) error {
	if errors.Is(err, repositories.ErrRefundExceedsAmount) {
		return &ValidationError{Fields: []FieldError{{Field: "amount_cents", Message: "refunds cannot exceed the transaction amount"}}}
	}
	return err
}

// Função que soma meses respeitando fim de mês
func addMonthsEndOfMonth(t time.Time, months int) time.Time {
	year, month, day := t.Date()
	loc := t.Location()

	// cria a data "normal"
	newDate := time.Date(year, month+time.Month(months), day, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), loc)

	// se "estourou" pro mês seguinte, corrige para último dia do mês esperado
	if newDate.Day() != day {
		newDate = time.Date(year, month+time.Month(months)+1, 0, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), loc)
	}

	return newDate
}
