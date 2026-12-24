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

type TransactionRepository struct {
	collection *mongo.Collection
}

func NewTransactionRepository() *TransactionRepository {
	return &TransactionRepository{
		collection: configs.MongoDatabase.Collection("transactions"),
	}
}

func (r *TransactionRepository) GetTransactions(ctx context.Context, filter bson.M) ([]models.Transaction, error) {
	slog.Debug("Searching transactions", "filter", filter)
	opts := options.Find().SetSort(bson.D{{Key: "transaction_date", Value: -1}})
	cursor, err := r.collection.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	transactions := make([]models.Transaction, 0)
	if err := cursor.All(ctx, &transactions); err != nil {
		return nil, err
	}

	return transactions, nil
}

// FindTransactionByID retorna mongo.ErrNoDocuments quando não existe ou é de outro usuário.
func (r *TransactionRepository) FindTransactionByID(ctx context.Context, id, userID bson.ObjectID) (models.Transaction, error) {
	var transaction models.Transaction
	err := r.collection.FindOne(ctx, bson.M{"_id": id, "user_id": userID}).Decode(&transaction)
	return transaction, err
}

func (r *TransactionRepository) CreateTransaction(ctx context.Context, transaction models.Transaction) (*mongo.InsertOneResult, error) {
	slog.Debug("Creating transaction")
	res, err := r.collection.InsertOne(ctx, transaction)
	if err != nil {
		slog.Debug("Error to create transaction", "error", err)
		return nil, err
	}

	return res, nil
}

func (r *TransactionRepository) ReplaceTransaction(ctx context.Context, id, userID bson.ObjectID, transaction models.Transaction) (*mongo.UpdateResult, error) {
	slog.Debug("Replacing transaction", "id", id)
	return r.collection.ReplaceOne(ctx, bson.M{"_id": id, "user_id": userID}, transaction)
}

func (r *TransactionRepository) DeleteTransaction(ctx context.Context, id, userID bson.ObjectID) (*mongo.DeleteResult, error) {
	slog.Debug("Deleting transaction", "id", id)
	return r.collection.DeleteOne(ctx, bson.M{"_id": id, "user_id": userID})
}

// CountByCreditCard conta os lançamentos do usuário vinculados ao cartão.
func (r *TransactionRepository) CountByCreditCard(ctx context.Context, userID, cardID bson.ObjectID) (int64, error) {
	return r.collection.CountDocuments(ctx, bson.M{"user_id": userID, "credit_card_id": cardID})
}
