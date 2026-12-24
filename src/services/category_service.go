package services

import (
	"context"
	"errors"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
	"log/slog"
	"regexp"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// ErrCategoryNotFound indica categoria inexistente ou de outro usuário.
var ErrCategoryNotFound = errors.New("category not found")

type CategoryService struct {
	repo repositories.CategoryRepository
}

func NewCategoryService() *CategoryService {
	return &CategoryService{
		repo: *repositories.NewCategoryRepository(),
	}
}

func (s *CategoryService) GetCategory(ctx context.Context, queryParam models.Category) ([]models.Category, error) {
	filter := bson.M{}

	if queryParam.Name != "" || queryParam.Type != "" {
		filter = bson.M{
			"$and": bson.A{
				bson.M{"name": bson.M{"$regex": regexp.QuoteMeta(queryParam.Name), "$options": "i"}},
				bson.M{"type": bson.M{"$regex": regexp.QuoteMeta(queryParam.Type), "$options": "i"}},
			},
		}
	}
	filter["user_id"] = queryParam.UserId

	return s.repo.GetCategory(ctx, filter)
}

func (s *CategoryService) CreateCategory(ctx context.Context, category models.Category) (*models.Category, error) {
	res, err := s.repo.CreateCategory(ctx, category)
	if err != nil {
		return nil, err
	}
	slog.Info("Category created", "id", res.InsertedID)

	category.ID = res.InsertedID.(bson.ObjectID)

	return &category, nil
}

func (s *CategoryService) UpdateCategory(ctx context.Context, userID bson.ObjectID, id string, input models.Category) (models.Category, error) {
	oid, err := parseID("id", id)
	if err != nil {
		return models.Category{}, err
	}

	res, err := s.repo.UpdateCategory(ctx, oid, userID, input)
	if err != nil {
		return models.Category{}, err
	}
	if res.MatchedCount == 0 {
		return models.Category{}, ErrCategoryNotFound
	}

	category, err := s.repo.FindByIDAndUser(ctx, oid, userID)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return models.Category{}, ErrCategoryNotFound
	}
	return category, err
}

func (s *CategoryService) DeleteCategory(ctx context.Context, userID bson.ObjectID, id string) error {
	oid, err := parseID("id", id)
	if err != nil {
		return err
	}

	res, err := s.repo.DeleteCategory(ctx, oid, userID)
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrCategoryNotFound
	}
	return nil
}
