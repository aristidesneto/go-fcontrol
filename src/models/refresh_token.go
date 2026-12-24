package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// RefreshToken guarda só o hash SHA-256 do token. family_id agrupa a cadeia de rotações
// de uma sessão, para revogar tudo quando um token já rotacionado é reapresentado.
type RefreshToken struct {
	ID        bson.ObjectID `bson:"_id,omitempty"`
	UserID    bson.ObjectID `bson:"user_id"`
	FamilyID  bson.ObjectID `bson:"family_id"`
	TokenHash string        `bson:"token_hash"`
	ExpiresAt time.Time     `bson:"expires_at"`
	RevokedAt *time.Time    `bson:"revoked_at,omitempty"`
	CreatedAt time.Time     `bson:"created_at"`
}
