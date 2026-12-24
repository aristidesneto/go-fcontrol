package repositories

import (
	"context"
	"go-fcontrol-api/src/configs"
	"go-fcontrol-api/src/models"
	"log/slog"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type CreditCardRepository struct {
	collection *mongo.Collection
}

func NewCreditCardRepository() *CreditCardRepository {
	return &CreditCardRepository{
		collection: configs.MongoDatabase.Collection("credit_cards"),
	}
}

// ListCreditCards retorna até limit cartões do usuário, ordenados por nome.
func (r *CreditCardRepository) ListCreditCards(ctx context.Context, userID bson.ObjectID, limit int64) ([]models.CreditCard, error) {
	opts := options.Find().SetSort(bson.D{{Key: "name", Value: 1}}).SetLimit(limit)
	cursor, err := r.collection.Find(ctx, bson.M{"user_id": userID}, opts)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	cards := make([]models.CreditCard, 0)
	if err := cursor.All(ctx, &cards); err != nil {
		return nil, err
	}

	return cards, nil
}

// FindByID retorna mongo.ErrNoDocuments quando o cartão não existe ou pertence a outro usuário.
func (r *CreditCardRepository) FindByID(ctx context.Context, id, userID bson.ObjectID) (models.CreditCard, error) {
	var card models.CreditCard
	err := r.collection.FindOne(ctx, bson.M{"_id": id, "user_id": userID}).Decode(&card)
	return card, err
}

func (r *CreditCardRepository) InsertCreditCard(ctx context.Context, card models.CreditCard) (*mongo.InsertOneResult, error) {
	slog.Debug("Creating credit card", "user_id", card.UserID)
	return r.collection.InsertOne(ctx, card)
}

// UpdateCreditCard altera os campos editáveis. O filtro inclui o dono para não alterar cartão de outro usuário.
func (r *CreditCardRepository) UpdateCreditCard(ctx context.Context, card models.CreditCard) (*mongo.UpdateResult, error) {
	filter := bson.M{"_id": card.ID, "user_id": card.UserID}
	update := bson.M{
		"$set": bson.M{
			"name":        card.Name,
			"closing_day": card.ClosingDay,
			"due_day":     card.DueDay,
			"limit_cents": card.LimitCents,
			"updated_at":  card.UpdatedAt,
		},
	}
	return r.collection.UpdateOne(ctx, filter, update)
}

func (r *CreditCardRepository) DeleteCreditCard(ctx context.Context, id, userID bson.ObjectID) (*mongo.DeleteResult, error) {
	slog.Debug("Deleting credit card", "id", id)
	return r.collection.DeleteOne(ctx, bson.M{"_id": id, "user_id": userID})
}
