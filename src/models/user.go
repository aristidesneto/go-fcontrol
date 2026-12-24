package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// User é o documento persistido. PasswordHash nunca sai pela API.
type User struct {
	ID           bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Name         string        `bson:"name" json:"name"`
	Email        string        `bson:"email" json:"email"`
	PasswordHash string        `bson:"password_hash" json:"-"`
	CreatedAt    time.Time     `bson:"created_at" json:"created_at"`
}

// UserInput é o payload de cadastro. Campos gerados pelo servidor não entram aqui.
type UserInput struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type UserResponse struct {
	ID    bson.ObjectID `form:"id" bson:"_id,omitempty" json:"id,omitempty"`
	Name  string        `form:"name" bson:"name" json:"name,omitempty"`
	Email string        `form:"email" bson:"email" json:"email,omitempty"`
}
