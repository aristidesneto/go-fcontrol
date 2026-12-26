package models

import (
	"time"

	"github.com/google/uuid"
)

// User é o registro persistido. PasswordHash nunca sai pela API.
type User struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}

// UserInput é o payload de cadastro. Campos gerados pelo servidor não entram aqui.
type UserInput struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// UserResponse é o usuário exposto pela API, sem dados sensíveis.
type UserResponse struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Email string    `json:"email"`
}
