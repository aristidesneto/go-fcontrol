package services

import (
	"context"
	"errors"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
	"strings"
	"time"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

const (
	maxCreditCardNameLength = 60
	maxCreditCardList       = 100
)

var (
	ErrCreditCardNotFound = errors.New("credit card not found")
	ErrCreditCardInUse    = errors.New("credit card is linked to transactions")
)

type CreditCardService struct {
	repo            repositories.CreditCardRepository
	transactionRepo repositories.TransactionRepository
}

func NewCreditCardService() *CreditCardService {
	return &CreditCardService{
		repo:            *repositories.NewCreditCardRepository(),
		transactionRepo: *repositories.NewTransactionRepository(),
	}
}

func (s *CreditCardService) ListCreditCards(ctx context.Context, userID string) ([]models.CreditCard, error) {
	uid, err := requiredUserID(userID)
	if err != nil {
		return nil, err
	}
	return s.repo.ListCreditCards(ctx, uid, maxCreditCardList)
}

func (s *CreditCardService) GetCreditCard(ctx context.Context, userID, id string) (models.CreditCard, error) {
	uid, err := requiredUserID(userID)
	if err != nil {
		return models.CreditCard{}, err
	}
	oid, err := parseID("id", id)
	if err != nil {
		return models.CreditCard{}, err
	}
	return s.findCard(ctx, oid, uid)
}

func (s *CreditCardService) CreateCreditCard(ctx context.Context, input models.CreditCardInput) (models.CreditCard, error) {
	input.Name = strings.TrimSpace(input.Name)
	if err := validateCreditCardInput(input); err != nil {
		return models.CreditCard{}, err
	}

	card := models.CreditCard{
		UserID:     input.UserID,
		Name:       input.Name,
		ClosingDay: input.ClosingDay,
		DueDay:     input.DueDay,
		LimitCents: input.LimitCents,
		CreatedAt:  time.Now().UTC(),
	}
	res, err := s.repo.InsertCreditCard(ctx, card)
	if err != nil {
		return models.CreditCard{}, err
	}
	card.ID = res.InsertedID.(bson.ObjectID)

	return card, nil
}

// UpdateCreditCard substitui os campos editáveis (PUT). O dono não muda.
func (s *CreditCardService) UpdateCreditCard(ctx context.Context, id string, input models.CreditCardInput) (models.CreditCard, error) {
	oid, err := parseID("id", id)
	if err != nil {
		return models.CreditCard{}, err
	}
	input.Name = strings.TrimSpace(input.Name)
	if err := validateCreditCardInput(input); err != nil {
		return models.CreditCard{}, err
	}

	now := time.Now().UTC()
	card := models.CreditCard{
		ID:         oid,
		UserID:     input.UserID,
		Name:       input.Name,
		ClosingDay: input.ClosingDay,
		DueDay:     input.DueDay,
		LimitCents: input.LimitCents,
		UpdatedAt:  &now,
	}
	res, err := s.repo.UpdateCreditCard(ctx, card)
	if err != nil {
		return models.CreditCard{}, err
	}
	if res.MatchedCount == 0 {
		return models.CreditCard{}, ErrCreditCardNotFound
	}

	return s.findCard(ctx, oid, input.UserID)
}

// DeleteCreditCard recusa a remoção quando há lançamentos vinculados, para não deixar referências órfãs.
func (s *CreditCardService) DeleteCreditCard(ctx context.Context, userID, id string) error {
	uid, err := requiredUserID(userID)
	if err != nil {
		return err
	}
	oid, err := parseID("id", id)
	if err != nil {
		return err
	}

	linked, err := s.transactionRepo.CountByCreditCard(ctx, uid, oid)
	if err != nil {
		return err
	}
	if linked > 0 {
		return ErrCreditCardInUse
	}

	res, err := s.repo.DeleteCreditCard(ctx, oid, uid)
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrCreditCardNotFound
	}
	return nil
}

func (s *CreditCardService) findCard(ctx context.Context, id, userID bson.ObjectID) (models.CreditCard, error) {
	card, err := s.repo.FindByID(ctx, id, userID)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return models.CreditCard{}, ErrCreditCardNotFound
	}
	return card, err
}

// requiredUserID converte user_id da query string; ausente é erro de validação, inválido é ErrInvalidID.
func requiredUserID(userID string) (bson.ObjectID, error) {
	if userID == "" {
		return bson.ObjectID{}, &ValidationError{Fields: []FieldError{{Field: "user_id", Message: "user_id is required"}}}
	}
	return parseID("user_id", userID)
}

func validateCreditCardInput(in models.CreditCardInput) error {
	var fields []FieldError
	add := func(field, message string) {
		fields = append(fields, FieldError{Field: field, Message: message})
	}

	if in.UserID.IsZero() {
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
