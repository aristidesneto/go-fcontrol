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
}

type CreditCardService struct {
	repo creditCardStore
}

func NewCreditCardService(repo creditCardStore) *CreditCardService {
	return &CreditCardService{repo: repo}
}

func (s *CreditCardService) ListCreditCards(ctx context.Context, userID uuid.UUID) ([]models.CreditCard, error) {
	return s.repo.ListCreditCards(ctx, userID, maxCreditCardList)
}

func (s *CreditCardService) GetCreditCard(ctx context.Context, userID, id uuid.UUID) (models.CreditCard, error) {
	card, err := s.repo.FindByID(ctx, id, userID)
	if errors.Is(err, repositories.ErrNotFound) {
		return models.CreditCard{}, ErrCreditCardNotFound
	}
	return card, err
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
		ClosingDay: input.ClosingDay,
		DueDay:     input.DueDay,
		LimitCents: input.LimitCents,
		CreatedAt:  time.Now().UTC(),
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

	now := time.Now().UTC()
	card := models.CreditCard{
		ID:         id,
		UserID:     userID,
		Name:       input.Name,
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

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}
