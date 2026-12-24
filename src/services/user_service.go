package services

import (
	"context"
	"fmt"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
	"log/slog"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"golang.org/x/crypto/bcrypt"
)

const (
	bcryptCost        = 12
	maxUserNameLength = 100
	minPasswordLength = 8
	// bcrypt ignora bytes além de 72; senhas maiores são recusadas em vez de truncadas.
	maxPasswordBytes = 72
	maxEmailLength   = 254
)

type UserService struct {
	repo repositories.UserRepository
}

func NewUserService() *UserService {
	return &UserService{
		repo: *repositories.NewUserRepository(),
	}
}

// CreateUser valida o cadastro, grava a senha como hash bcrypt e devolve o usuário sem o hash.
func (s *UserService) CreateUser(ctx context.Context, input models.UserInput) (*models.UserResponse, error) {
	name := strings.TrimSpace(input.Name)
	email := normalizeEmail(input.Email)
	if err := validateUserInput(name, email, input.Password); err != nil {
		return nil, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcryptCost)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	user := models.User{
		Name:         name,
		Email:        email,
		PasswordHash: string(hash),
		CreatedAt:    time.Now().UTC(),
	}
	res, err := s.repo.CreateUser(ctx, user)
	if mongo.IsDuplicateKeyError(err) {
		return nil, &ValidationError{Fields: []FieldError{{Field: "email", Message: "email already registered"}}}
	}
	if err != nil {
		return nil, err
	}
	slog.Info("User created", "id", res.InsertedID)

	return &models.UserResponse{
		ID:    res.InsertedID.(bson.ObjectID),
		Name:  name,
		Email: email,
	}, nil
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func validateUserInput(name, email, password string) error {
	var fields []FieldError
	add := func(field, message string) {
		fields = append(fields, FieldError{Field: field, Message: message})
	}

	switch {
	case name == "":
		add("name", "name is required")
	case utf8.RuneCountInString(name) > maxUserNameLength:
		add("name", "name must have at most 100 characters")
	}

	// ParseAddress aceita "Nome <a@b.c>"; exigir igualdade rejeita formatos com nome de exibição.
	if addr, err := mail.ParseAddress(email); email == "" || err != nil || addr.Address != email || len(email) > maxEmailLength {
		add("email", "email is invalid")
	}

	switch {
	case utf8.RuneCountInString(password) < minPasswordLength:
		add("password", "password must have at least 8 characters")
	case len(password) > maxPasswordBytes:
		add("password", "password must have at most 72 bytes")
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}
