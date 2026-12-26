package services

import (
	"context"
	"errors"
	"fmt"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ErrCategoryNotFound indica categoria inexistente ou de outro usuário.
var ErrCategoryNotFound = errors.New("category not found")

const maxCategoryNameLength = 60

// categoryStore é o que o service precisa do repositório de categorias.
type categoryStore interface {
	ListCategories(ctx context.Context, userID uuid.UUID, name, categoryType string) ([]models.Category, error)
	InsertCategory(ctx context.Context, category models.Category) error
	UpdateCategory(ctx context.Context, id, userID uuid.UUID, category models.Category) (models.Category, error)
	DeleteCategory(ctx context.Context, id, userID uuid.UUID) error
}

type CategoryService struct {
	repo categoryStore
}

func NewCategoryService(repo categoryStore) *CategoryService {
	return &CategoryService{repo: repo}
}

func (s *CategoryService) GetCategory(ctx context.Context, userID uuid.UUID, name, categoryType string) ([]models.Category, error) {
	return s.repo.ListCategories(ctx, userID, strings.TrimSpace(name), categoryType)
}

func (s *CategoryService) CreateCategory(ctx context.Context, category models.Category) (models.Category, error) {
	if err := validateCategory(&category); err != nil {
		return models.Category{}, err
	}

	id, err := uuid.NewV7()
	if err != nil {
		return models.Category{}, fmt.Errorf("generate category id: %w", err)
	}
	category.ID = id

	if err := s.repo.InsertCategory(ctx, category); err != nil {
		return models.Category{}, err
	}
	slog.Info("Category created", "id", id.String())
	return category, nil
}

func (s *CategoryService) UpdateCategory(ctx context.Context, userID, id uuid.UUID, input models.Category) (models.Category, error) {
	if err := validateCategory(&input); err != nil {
		return models.Category{}, err
	}

	category, err := s.repo.UpdateCategory(ctx, id, userID, input)
	if errors.Is(err, repositories.ErrNotFound) {
		return models.Category{}, ErrCategoryNotFound
	}
	return category, err
}

func (s *CategoryService) DeleteCategory(ctx context.Context, userID, id uuid.UUID) error {
	err := s.repo.DeleteCategory(ctx, id, userID)
	if errors.Is(err, repositories.ErrNotFound) {
		return ErrCategoryNotFound
	}
	return err
}

// validateCategory normaliza o nome e aplica as regras de domínio da categoria.
func validateCategory(c *models.Category) error {
	c.Name = strings.TrimSpace(c.Name)

	var fields []FieldError
	add := func(field, msg string) {
		fields = append(fields, FieldError{Field: field, Message: msg})
	}

	switch n := utf8.RuneCountInString(c.Name); {
	case n == 0:
		add("name", "name is required")
	case n > maxCategoryNameLength:
		add("name", "name must have at most 60 characters")
	}
	if c.Type != string(models.IncomeTransaction) && c.Type != string(models.ExpenseTransaction) {
		add("type", "type must be income or expense")
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}
