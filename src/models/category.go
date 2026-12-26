package models

import "github.com/google/uuid"

type Category struct {
	ID     uuid.UUID `json:"id"`
	UserID uuid.UUID `json:"user_id"`
	Name   string    `json:"name"`
	Color  string    `json:"color"`
	Type   string    `json:"type"`
}
