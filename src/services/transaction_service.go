package services

import (
	"context"
	"errors"
	"fmt"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
	"log/slog"
	"math"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// maxInstallments limita o número de parcelas geradas por lançamento (30 anos).
const maxInstallments = 360

var (
	ErrInvalidID           = errors.New("invalid id")
	ErrTransactionNotFound = errors.New("transaction not found")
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
	UserID     string
	CategoryID string
	Type       string // "expense" (padrão), "income" ou "all"
	Month      string // YYYY-MM; vazio usa o mês atual
	Name       string // busca parcial, sem diferenciar maiúsculas, em description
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
	repo           repositories.TransactionRepository
	categoryRepo   repositories.CategoryRepository
	creditCardRepo repositories.CreditCardRepository
}

func NewTransactionService() *TransactionService {
	return &TransactionService{
		repo:           *repositories.NewTransactionRepository(),
		categoryRepo:   *repositories.NewCategoryRepository(),
		creditCardRepo: *repositories.NewCreditCardRepository(),
	}
}

func (s *TransactionService) GetTransactions(ctx context.Context, f TransactionFilter) ([]models.Transaction, error) {
	filter := bson.M{}
	var fields []FieldError
	add := func(field, msg string) {
		fields = append(fields, FieldError{Field: field, Message: msg})
	}

	if f.UserID != "" {
		id, err := parseID("user_id", f.UserID)
		if err != nil {
			return nil, err
		}
		filter["user_id"] = id
	}
	if f.CategoryID != "" {
		id, err := parseID("category_id", f.CategoryID)
		if err != nil {
			return nil, err
		}
		filter["category_id"] = id
	}

	start, end, err := monthRange(f.Month, time.Now())
	if err != nil {
		add("month", "month must be in format YYYY-MM")
	} else {
		// Cartão: vale pela fatura (parcela ou lançamento único).
		// Demais parcelados: vale pelo vencimento da parcela.
		// Demais sem parcelas: vale pela data do lançamento.
		month := start.Format("2006-01")
		filter["$or"] = bson.A{
			bson.M{"installments": bson.M{"$elemMatch": bson.M{"invoice_month": month}}},
			bson.M{"installments": bson.M{"$elemMatch": bson.M{"invoice_month": bson.M{"$exists": false}, "due_date": bson.M{"$gte": start, "$lt": end}}}},
			bson.M{"installments.0": bson.M{"$exists": false}, "invoice_month": month},
			bson.M{"installments.0": bson.M{"$exists": false}, "invoice_month": bson.M{"$exists": false}, "transaction_date": bson.M{"$gte": start, "$lt": end}},
		}
	}

	switch f.Type {
	case "", string(models.ExpenseTransaction):
		filter["type"] = models.ExpenseTransaction
	case string(models.IncomeTransaction):
		filter["type"] = models.IncomeTransaction
	case "all":
	default:
		add("type", "type must be expense, income or all")
	}

	if name := strings.TrimSpace(f.Name); name != "" {
		filter["description"] = bson.M{"$regex": regexp.QuoteMeta(name), "$options": "i"}
	}

	if len(fields) > 0 {
		return nil, &ValidationError{Fields: fields}
	}

	return s.repo.GetTransactions(ctx, filter)
}

func (s *TransactionService) GetTransactionByID(ctx context.Context, userID bson.ObjectID, id string) (models.Transaction, error) {
	oid, err := parseID("id", id)
	if err != nil {
		return models.Transaction{}, err
	}

	transaction, err := s.repo.FindTransactionByID(ctx, oid, userID)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return models.Transaction{}, ErrTransactionNotFound
	}
	return transaction, err
}

func (s *TransactionService) CreateTransaction(ctx context.Context, transaction models.Transaction) (*models.Transaction, error) {
	transaction.ID = bson.ObjectID{}
	transaction.CreatedAt = time.Now().UTC()
	transaction.UpdatedAt = nil

	if err := s.validateTransaction(ctx, transaction); err != nil {
		return nil, err
	}
	invoice, err := s.applyCreditCard(ctx, &transaction)
	if err != nil {
		return nil, err
	}
	transaction.Installments = buildSchedule(transaction, invoice, nil)
	transaction.InstallmentCount = normalizeInstallmentCount(transaction.InstallmentCount)

	res, err := s.repo.CreateTransaction(ctx, transaction)
	if err != nil {
		return nil, err
	}
	slog.Info("Transaction created", "id", res.InsertedID)

	transaction.ID = res.InsertedID.(bson.ObjectID)
	return &transaction, nil
}

// UpdateTransaction substitui o lançamento inteiro (PUT). Datas de pagamento
// das parcelas são preservadas quando a quantidade de parcelas não muda.
func (s *TransactionService) UpdateTransaction(ctx context.Context, userID bson.ObjectID, id string, input models.Transaction) (*models.Transaction, error) {
	oid, err := parseID("id", id)
	if err != nil {
		return nil, err
	}

	existing, err := s.repo.FindTransactionByID(ctx, oid, userID)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrTransactionNotFound
	}
	if err != nil {
		return nil, err
	}

	input.ID = oid
	input.UserId = userID
	input.CreatedAt = existing.CreatedAt
	now := time.Now().UTC()
	input.UpdatedAt = &now

	if err := s.validateTransaction(ctx, input); err != nil {
		return nil, err
	}
	invoice, err := s.applyCreditCard(ctx, &input)
	if err != nil {
		return nil, err
	}
	input.Installments = buildSchedule(input, invoice, existing.Installments)
	input.InstallmentCount = normalizeInstallmentCount(input.InstallmentCount)

	res, err := s.repo.ReplaceTransaction(ctx, oid, userID, input)
	if err != nil {
		return nil, err
	}
	if res.MatchedCount == 0 {
		return nil, ErrTransactionNotFound
	}

	return &input, nil
}

func (s *TransactionService) DeleteTransaction(ctx context.Context, userID bson.ObjectID, id string) error {
	oid, err := parseID("id", id)
	if err != nil {
		return err
	}

	res, err := s.repo.DeleteTransaction(ctx, oid, userID)
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrTransactionNotFound
	}
	return nil
}

func (s *TransactionService) validateTransaction(ctx context.Context, t models.Transaction) error {
	var fields []FieldError
	add := func(field, message string) {
		fields = append(fields, FieldError{Field: field, Message: message})
	}

	if t.UserId.IsZero() {
		add("user_id", "user_id is required")
	}
	if t.Type != models.IncomeTransaction && t.Type != models.ExpenseTransaction {
		add("type", "type must be income or expense")
	}
	if t.Amount <= 0 {
		add("amount", "amount must be greater than zero")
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

	if t.CategoryID.IsZero() {
		add("category_id", "category_id is required")
	} else {
		category, err := s.categoryRepo.FindByIDAndUser(ctx, t.CategoryID, t.UserId)
		switch {
		case errors.Is(err, mongo.ErrNoDocuments):
			add("category_id", "category not found")
		case err != nil:
			return err
		case category.Type != string(t.Type):
			add("category_id", "category type does not match transaction type")
		}
	}

	if t.PaymentMethod == models.CreditCardPayment {
		if t.CreditCardID.IsZero() {
			add("credit_card_id", "credit_card_id is required for credit_card payments")
		}
	} else if !t.CreditCardID.IsZero() {
		add("credit_card_id", "credit_card_id is only allowed with credit_card payment_method")
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// cardInvoice é a fatura do lançamento com cartão: cartão e mês de vencimento da 1ª parcela (dia 1, UTC).
type cardInvoice struct {
	card     models.CreditCard
	firstDue time.Time
}

// applyCreditCard define fatura e vencimento do lançamento com cartão, sobrescrevendo o vencimento enviado pelo cliente.
// invoice_month (YYYY-MM) é o mês de vencimento da fatura e pode ser informado para lançamentos retroativos.
// Sem invoice_month, usa a fatura da data da compra. Sem cartão, limpa a fatura e retorna nil.
func (s *TransactionService) applyCreditCard(ctx context.Context, t *models.Transaction) (*cardInvoice, error) {
	requested := t.InvoiceMonth
	t.InvoiceMonth = ""
	if t.PaymentMethod != models.CreditCardPayment {
		return nil, nil
	}

	card, err := s.creditCardRepo.FindByID(ctx, t.CreditCardID, t.UserId)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, &ValidationError{Fields: []FieldError{{Field: "credit_card_id", Message: "credit card not found"}}}
	}
	if err != nil {
		return nil, err
	}

	var firstDue time.Time
	if requested != "" {
		firstDue, err = time.Parse("2006-01", requested)
		if err != nil {
			return nil, &ValidationError{Fields: []FieldError{{Field: "invoice_month", Message: "invoice_month must be in YYYY-MM format"}}}
		}
	} else {
		firstDue = invoiceDueMonth(invoiceCloseMonth(t.TransactionDate, card.ClosingDay), card)
	}

	inv := &cardInvoice{card: card, firstDue: firstDue}
	t.InvoiceMonth = firstDue.Format("2006-01")
	t.DueDate = dueDateIn(firstDue, card.DueDay)
	return inv, nil
}

// buildSchedule gera as parcelas de um lançamento. Sem parcelamento retorna nil.
// O valor é dividido em centavos; a diferença de arredondamento vai para a última parcela.
// Com cartão (inv não nulo), cada parcela pertence à fatura do seu mês e vence na data dela.
func buildSchedule(t models.Transaction, inv *cardInvoice, previous []models.Installment) []models.Installment {
	count := t.InstallmentCount
	if count <= 1 {
		return nil
	}

	totalCents := int64(math.Round(t.Amount * 100))
	baseCents := totalCents / int64(count)
	remainder := totalCents - baseCents*int64(count)

	installments := make([]models.Installment, count)
	for i := range installments {
		cents := baseCents
		if i == count-1 {
			cents += remainder
		}

		inst := models.Installment{
			Number:  i + 1,
			DueDate: addMonthsEndOfMonth(t.DueDate, i),
			Amount:  float64(cents) / 100,
		}
		if inv != nil {
			dueMonth := inv.firstDue.AddDate(0, i, 0)
			inst.InvoiceMonth = dueMonth.Format("2006-01")
			inst.DueDate = dueDateIn(dueMonth, inv.card.DueDay)
		}
		if len(previous) == count {
			inst.PaidDate = previous[i].PaidDate
		}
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
		return 0
	}
	return count
}

func isValidPaymentMethod(m models.PaymentMethod) bool {
	switch m {
	case models.CashPayment, models.BankTransfer, models.CreditCardPayment, models.DebitCardPayment, models.PixPayment:
		return true
	}
	return false
}

func parseID(field, value string) (bson.ObjectID, error) {
	id, err := bson.ObjectIDFromHex(value)
	if err != nil {
		return bson.ObjectID{}, fmt.Errorf("%w: %s", ErrInvalidID, field)
	}
	return id, nil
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
