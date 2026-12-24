package repositories

import (
	"context"
	"errors"
	"go-fcontrol-api/src/configs"
	"go-fcontrol-api/src/models"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type RefreshTokenRepository struct {
	collection *mongo.Collection
}

func NewRefreshTokenRepository() *RefreshTokenRepository {
	return &RefreshTokenRepository{
		collection: configs.MongoDatabase.Collection("refresh_tokens"),
	}
}

// EnsureIndexes cria os índices de refresh_tokens. Deve rodar na inicialização.
// O índice TTL em expires_at remove tokens expirados automaticamente.
func (r *RefreshTokenRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.collection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "token_hash", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("uniq_token_hash"),
		},
		{
			Keys:    bson.D{{Key: "family_id", Value: 1}},
			Options: options.Index().SetName("family_id"),
		},
		{
			Keys:    bson.D{{Key: "expires_at", Value: 1}},
			Options: options.Index().SetExpireAfterSeconds(0).SetName("ttl_expires_at"),
		},
	})
	return err
}

func (r *RefreshTokenRepository) Insert(ctx context.Context, token models.RefreshToken) error {
	_, err := r.collection.InsertOne(ctx, token)
	return err
}

// FindByHash retorna o token pelo hash, inclusive revogado.
func (r *RefreshTokenRepository) FindByHash(ctx context.Context, hash string) (models.RefreshToken, error) {
	var token models.RefreshToken
	err := r.collection.FindOne(ctx, bson.M{"token_hash": hash}).Decode(&token)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return token, ErrNotFound
	}
	return token, err
}

// RevokeIfActive marca o token como revogado somente se ainda estiver ativo.
// Retorna false quando outra requisição já o revogou, o que é o sinal de reuso concorrente.
func (r *RefreshTokenRepository) RevokeIfActive(ctx context.Context, id bson.ObjectID, at time.Time) (bool, error) {
	res, err := r.collection.UpdateOne(ctx,
		bson.M{"_id": id, "revoked_at": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"revoked_at": at}},
	)
	if err != nil {
		return false, err
	}
	return res.MatchedCount == 1, nil
}

// RevokeFamily revoga todos os tokens ativos de uma sessão.
func (r *RefreshTokenRepository) RevokeFamily(ctx context.Context, familyID bson.ObjectID, at time.Time) error {
	_, err := r.collection.UpdateMany(ctx,
		bson.M{"family_id": familyID, "revoked_at": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"revoked_at": at}},
	)
	return err
}
