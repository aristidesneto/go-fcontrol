package repositories

import (
	"context"
	"errors"
	"go-fcontrol-api/src/configs"
	"go-fcontrol-api/src/models"
	"log/slog"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ErrNotFound indica que nenhum documento correspondeu à busca.
var ErrNotFound = errors.New("repositories: not found")

type UserRepository struct {
	collection *mongo.Collection
}

func NewUserRepository() *UserRepository {
	return &UserRepository{
		collection: configs.MongoDatabase.Collection("users"),
	}
}

// EnsureIndexes cria o índice único de e-mail. Deve rodar na inicialização.
func (r *UserRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "email", Value: 1}},
		Options: options.Index().SetUnique(true).SetName("uniq_email"),
	})
	return err
}

func (r *UserRepository) CreateUser(ctx context.Context, user models.User) (*mongo.InsertOneResult, error) {
	slog.Debug("Creating user", "email", user.Email)
	res, err := r.collection.InsertOne(ctx, user)
	if err != nil {
		slog.Debug("Error to create user", "error", err)
		return nil, err
	}

	return res, nil
}

// FindUserByEmail retorna o usuário completo, inclusive password_hash. Uso restrito ao login.
func (r *UserRepository) FindUserByEmail(ctx context.Context, email string) (models.User, error) {
	var user models.User
	err := r.collection.FindOne(ctx, bson.M{"email": email}).Decode(&user)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return user, ErrNotFound
	}
	return user, err
}

// FindUserByID retorna o usuário sem password_hash.
func (r *UserRepository) FindUserByID(ctx context.Context, id bson.ObjectID) (models.UserResponse, error) {
	var user models.UserResponse
	opts := options.FindOne().SetProjection(bson.M{"password_hash": 0})
	err := r.collection.FindOne(ctx, bson.M{"_id": id}, opts).Decode(&user)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return user, ErrNotFound
	}
	return user, err
}
