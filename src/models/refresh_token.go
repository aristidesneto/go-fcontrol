package models

import (
	"time"

	"github.com/google/uuid"
)

// RefreshToken guarda só o hash SHA-256 do token. FamilyID agrupa a cadeia de rotações
// de uma sessão, para revogar tudo quando um token já rotacionado é reapresentado.
type RefreshToken struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	FamilyID  uuid.UUID
	TokenHash string
	ExpiresAt time.Time
	RevokedAt *time.Time
	CreatedAt time.Time
}
