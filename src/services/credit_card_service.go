package services

import (
	"context"
	"errors"
	"fmt"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	maxCreditCardNameLength = 60
	maxCreditCardList       = 100
	maxInvoicePageSize      = 100
)

// Status da fatura, derivado dos totais: empty (sem parcelas), unpaid, partial ou paid.
const (
	invoiceStatusEmpty   = "empty"
	invoiceStatusUnpaid  = "unpaid"
	invoiceStatusPartial = "partial"
	invoiceStatusPaid    = "paid"
)

var (
	ErrCreditCardNotFound = errors.New("credit card not found")
	ErrCreditCardInUse    = errors.New("credit card is linked to transactions")
)

// creditCardStore é o que o service precisa do repositório de cartões.
type creditCardStore interface {
	ListCreditCards(ctx context.Context, userID uuid.UUID, limit int) ([]models.CreditCard, error)
	FindByID(ctx context.Context, id, userID uuid.UUID) (models.CreditCard, error)
	InsertCreditCard(ctx context.Context, card models.CreditCard) error
	UpdateCreditCard(ctx context.Context, card models.CreditCard) (models.CreditCard, error)
	DeleteCreditCard(ctx context.Context, id, userID uuid.UUID) error
	CardSummaryTotals(ctx context.Context, userID uuid.UUID, month, today string) ([]repositories.CardTotals, error)
	InvoiceTotals(ctx context.Context, userID, cardID uuid.UUID, month string) (repositories.InvoiceTotals, error)
	InvoiceItems(ctx context.Context, userID, cardID uuid.UUID, month string, limit, offset int) ([]models.CreditCardInvoiceItem, error)
	SetInvoicePaid(ctx context.Context, userID, cardID uuid.UUID, invoiceMonth string, paid *time.Time) (int64, error)
}

type CreditCardService struct {
	repo creditCardStore
	now  func() time.Time
}

func NewCreditCardService(repo creditCardStore) *CreditCardService {
	return &CreditCardService{repo: repo, now: time.Now}
}

func (s *CreditCardService) ListCreditCards(ctx context.Context, userID uuid.UUID) ([]models.CreditCard, error) {
	return s.repo.ListCreditCards(ctx, userID, maxCreditCardList)
}

func (s *CreditCardService) GetCreditCard(ctx context.Context, userID, id uuid.UUID) (models.CreditCard, error) {
	return s.findCard(ctx, userID, id)
}

// GetCreditCardSummary devolve, para cada cartão, a fatura do mês e o limite usado.
// Limite usado = parcelas não pagas de faturas a partir do mês atual, em qualquer data futura.
// Limite disponível = limite - usado; negativo quando o uso excede o limite; nulo sem limite.
func (s *CreditCardService) GetCreditCardSummary(ctx context.Context, userID uuid.UUID, month string) ([]models.CreditCardSummary, error) {
	now := s.now()
	start, err := invoiceMonthStart(month, now)
	if err != nil {
		return nil, err
	}
	cards, err := s.repo.ListCreditCards(ctx, userID, maxCreditCardList)
	if err != nil {
		return nil, err
	}
	totals, err := s.repo.CardSummaryTotals(ctx, userID, start.Format("2006-01"), now.In(financeLocation).Format("2006-01"))
	if err != nil {
		return nil, err
	}
	byCard := make(map[uuid.UUID]repositories.CardTotals, len(totals))
	for _, t := range totals {
		byCard[t.CreditCardID] = t
	}

	summaries := make([]models.CreditCardSummary, 0, len(cards))
	for _, card := range cards {
		t := byCard[card.ID]
		closing, due := invoiceDates(card, start)
		summary := models.CreditCardSummary{
			CreditCardID:      card.ID,
			Name:              card.Name,
			LastFour:          card.LastFour,
			ClosingDay:        card.ClosingDay,
			DueDay:            card.DueDay,
			LimitCents:        card.LimitCents,
			InvoiceMonth:      start.Format("2006-01"),
			ClosingDate:       closing.Format("2006-01-02"),
			DueDate:           due.Format("2006-01-02"),
			InvoiceTotalCents: t.InvoiceTotalCents,
			InvoicePaidCents:  t.InvoicePaidCents,
			InvoiceStatus:     invoiceStatus(t.InstallmentsCount, t.InvoiceTotalCents, t.InvoicePaidCents),
			InstallmentsCount: t.InstallmentsCount,
			UsedLimitCents:    t.OpenCents,
			BestPurchaseDay:   card.ClosingDay,
		}
		if card.LimitCents != nil {
			available := *card.LimitCents - t.OpenCents
			summary.AvailableLimitCents = &available
		}
		summaries = append(summaries, summary)
	}
	return summaries, nil
}

// GetCreditCardInvoice devolve o cabeçalho da fatura do mês e uma página das suas parcelas.
func (s *CreditCardService) GetCreditCardInvoice(ctx context.Context, userID, id uuid.UUID, month string, page, pageSize int) (models.CreditCardInvoice, error) {
	start, err := invoiceMonthStart(month, s.now())
	if err != nil {
		return models.CreditCardInvoice{}, err
	}
	var fields []FieldError
	if page < 1 {
		fields = append(fields, FieldError{Field: "page", Message: "page must be at least 1"})
	}
	if pageSize < 1 || pageSize > maxInvoicePageSize {
		fields = append(fields, FieldError{Field: "page_size", Message: "page_size must be between 1 and 100"})
	}
	if len(fields) > 0 {
		return models.CreditCardInvoice{}, &ValidationError{Fields: fields}
	}

	card, err := s.findCard(ctx, userID, id)
	if err != nil {
		return models.CreditCardInvoice{}, err
	}
	header, err := s.invoiceHeader(ctx, userID, card, start)
	if err != nil {
		return models.CreditCardInvoice{}, err
	}
	items, err := s.repo.InvoiceItems(ctx, userID, card.ID, header.InvoiceMonth, pageSize, (page-1)*pageSize)
	if err != nil {
		return models.CreditCardInvoice{}, err
	}

	total := header.InstallmentsCount
	return models.CreditCardInvoice{
		CreditCardInvoiceHeader: header,
		Items:                   items,
		Pagination: models.InvoicePagination{
			Page:       page,
			PageSize:   pageSize,
			TotalItems: total,
			TotalPages: (total + pageSize - 1) / pageSize,
		},
	}, nil
}

// PayCreditCardInvoice marca (paidDate em YYYY-MM-DD) ou desmarca (nil) todas as parcelas da fatura do mês.
// Fatura sem parcelas retorna ValidationError; nada é alterado.
func (s *CreditCardService) PayCreditCardInvoice(ctx context.Context, userID, id uuid.UUID, month string, paidDate *string) (models.CreditCardInvoiceHeader, error) {
	start, err := invoiceMonthStart(month, s.now())
	if err != nil {
		return models.CreditCardInvoiceHeader{}, err
	}
	var paid *time.Time
	if paidDate != nil {
		day, err := time.ParseInLocation("2006-01-02", *paidDate, financeLocation)
		if err != nil {
			return models.CreditCardInvoiceHeader{}, &ValidationError{Fields: []FieldError{{Field: "paid_date", Message: "paid_date must be in format YYYY-MM-DD"}}}
		}
		normalized := normalizeFinancialDate(day)
		paid = &normalized
	}

	card, err := s.findCard(ctx, userID, id)
	if err != nil {
		return models.CreditCardInvoiceHeader{}, err
	}
	affected, err := s.repo.SetInvoicePaid(ctx, userID, card.ID, start.Format("2006-01"), paid)
	if err != nil {
		return models.CreditCardInvoiceHeader{}, err
	}
	if affected == 0 {
		return models.CreditCardInvoiceHeader{}, &ValidationError{Fields: []FieldError{{Field: "month", Message: "invoice has no installments"}}}
	}
	slog.Info("Credit card invoice payment updated", "credit_card_id", card.ID.String(), "month", start.Format("2006-01"))
	return s.invoiceHeader(ctx, userID, card, start)
}

// findCard retorna ErrCreditCardNotFound quando o cartão não existe ou pertence a outro usuário.
func (s *CreditCardService) findCard(ctx context.Context, userID, id uuid.UUID) (models.CreditCard, error) {
	card, err := s.repo.FindByID(ctx, id, userID)
	if errors.Is(err, repositories.ErrNotFound) {
		return models.CreditCard{}, ErrCreditCardNotFound
	}
	return card, err
}

// invoiceHeader monta o cabeçalho da fatura de dueMonth (mês de vencimento) com os totais do banco.
func (s *CreditCardService) invoiceHeader(ctx context.Context, userID uuid.UUID, card models.CreditCard, dueMonth time.Time) (models.CreditCardInvoiceHeader, error) {
	totals, err := s.repo.InvoiceTotals(ctx, userID, card.ID, dueMonth.Format("2006-01"))
	if err != nil {
		return models.CreditCardInvoiceHeader{}, err
	}
	closing, due := invoiceDates(card, dueMonth)
	status := invoiceStatus(totals.InstallmentsCount, totals.TotalCents, totals.PaidCents)

	header := models.CreditCardInvoiceHeader{
		CreditCardID:      card.ID,
		Name:              card.Name,
		InvoiceMonth:      dueMonth.Format("2006-01"),
		ClosingDate:       closing.Format("2006-01-02"),
		DueDate:           due.Format("2006-01-02"),
		TotalCents:        totals.TotalCents,
		PaidCents:         totals.PaidCents,
		InstallmentsCount: totals.InstallmentsCount,
		Status:            status,
	}
	if status == invoiceStatusPaid {
		header.PaidDate = totals.PaidDate
	}
	return header, nil
}

// invoiceMonthStart converte month (YYYY-MM, vazio = mês atual) para o primeiro dia do mês no fuso financeiro.
func invoiceMonthStart(month string, now time.Time) (time.Time, error) {
	start, _, err := monthRange(month, now)
	if err != nil {
		return time.Time{}, &ValidationError{Fields: []FieldError{{Field: "month", Message: "month must be in format YYYY-MM"}}}
	}
	return start, nil
}

// invoiceDates devolve fechamento e vencimento da fatura cujo vencimento cai em dueMonth.
// Espelha invoiceDueMonth: o vencimento cai no mês seguinte ao fechamento quando due_day <= closing_day.
func invoiceDates(card models.CreditCard, dueMonth time.Time) (closing, due time.Time) {
	closeMonth := dueMonth
	if card.DueDay <= card.ClosingDay {
		closeMonth = dueMonth.AddDate(0, -1, 0)
	}
	return dueDateIn(closeMonth, card.ClosingDay), dueDateIn(dueMonth, card.DueDay)
}

func invoiceStatus(count int, total, paid int64) string {
	switch {
	case count == 0:
		return invoiceStatusEmpty
	case paid == 0 && total != 0:
		return invoiceStatusUnpaid
	case paid >= total:
		return invoiceStatusPaid
	default:
		return invoiceStatusPartial
	}
}

func (s *CreditCardService) CreateCreditCard(ctx context.Context, input models.CreditCardInput) (models.CreditCard, error) {
	input.Name = strings.TrimSpace(input.Name)
	if err := validateCreditCardInput(input); err != nil {
		return models.CreditCard{}, err
	}

	id, err := uuid.NewV7()
	if err != nil {
		return models.CreditCard{}, fmt.Errorf("generate credit card id: %w", err)
	}
	card := models.CreditCard{
		ID:         id,
		UserID:     input.UserID,
		Name:       input.Name,
		LastFour:   input.LastFour,
		ClosingDay: input.ClosingDay,
		DueDay:     input.DueDay,
		LimitCents: input.LimitCents,
		CreatedAt:  s.now().UTC(),
	}
	if err := s.repo.InsertCreditCard(ctx, card); err != nil {
		return models.CreditCard{}, err
	}
	slog.Info("Credit card created", "id", id.String())
	return card, nil
}

// UpdateCreditCard substitui os campos editáveis (PUT). O dono não muda.
func (s *CreditCardService) UpdateCreditCard(ctx context.Context, userID, id uuid.UUID, input models.CreditCardInput) (models.CreditCard, error) {
	input.UserID = userID
	input.Name = strings.TrimSpace(input.Name)
	if err := validateCreditCardInput(input); err != nil {
		return models.CreditCard{}, err
	}

	now := s.now().UTC()
	card := models.CreditCard{
		ID:         id,
		UserID:     userID,
		Name:       input.Name,
		LastFour:   input.LastFour,
		ClosingDay: input.ClosingDay,
		DueDay:     input.DueDay,
		LimitCents: input.LimitCents,
		UpdatedAt:  &now,
	}
	updated, err := s.repo.UpdateCreditCard(ctx, card)
	if errors.Is(err, repositories.ErrNotFound) {
		return models.CreditCard{}, ErrCreditCardNotFound
	}
	return updated, err
}

// DeleteCreditCard remove o cartão. O banco recusa a remoção quando há lançamentos vinculados (FK RESTRICT).
func (s *CreditCardService) DeleteCreditCard(ctx context.Context, userID, id uuid.UUID) error {
	err := s.repo.DeleteCreditCard(ctx, id, userID)
	switch {
	case errors.Is(err, repositories.ErrNotFound):
		return ErrCreditCardNotFound
	case errors.Is(err, repositories.ErrInUse):
		return ErrCreditCardInUse
	}
	return err
}

func isLastFour(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func validateCreditCardInput(in models.CreditCardInput) error {
	var fields []FieldError
	add := func(field, message string) {
		fields = append(fields, FieldError{Field: field, Message: message})
	}

	if in.UserID == uuid.Nil {
		add("user_id", "user_id is required")
	}
	switch {
	case in.Name == "":
		add("name", "name is required")
	case utf8.RuneCountInString(in.Name) > maxCreditCardNameLength:
		add("name", "name must have at most 60 characters")
	}
	if in.ClosingDay < 1 || in.ClosingDay > 31 {
		add("closing_day", "closing_day must be between 1 and 31")
	}
	if in.DueDay < 1 || in.DueDay > 31 {
		add("due_day", "due_day must be between 1 and 31")
	}
	if in.LimitCents != nil && *in.LimitCents < 0 {
		add("limit_cents", "limit_cents must be zero or greater")
	}
	if in.LastFour != nil && !isLastFour(*in.LastFour) {
		add("last_four", "last_four must be exactly 4 digits")
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}
