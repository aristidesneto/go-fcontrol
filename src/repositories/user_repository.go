package repositories

import (
	"context"
	"errors"
	"fmt"
	"go-fcontrol-api/src/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound indica que nenhum registro correspondeu à busca.
var ErrNotFound = errors.New("repositories: not found")

// ErrEmailTaken indica que o e-mail já está cadastrado.
var ErrEmailTaken = errors.New("repositories: email already registered")

const usersEmailConstraint = "users_email_key"

type UserRepository struct {
	db *pgxpool.Pool
}

func NewUserRepository(db *pgxpool.Pool) *UserRepository {
	return &UserRepository{db: db}
}

// CreateUser grava o usuário. E-mail duplicado retorna ErrEmailTaken.
func (r *UserRepository) CreateUser(ctx context.Context, user models.User) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO users (id, name, email, password_hash, created_at) VALUES ($1, $2, $3, $4, $5)`,
		user.ID, user.Name, user.Email, user.PasswordHash, user.CreatedAt,
	)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == usersEmailConstraint {
		return ErrEmailTaken
	}
	if err != nil {
		return fmt.Errorf("insert user: %w", err)
	}
	return nil
}

// FindUserByEmail retorna o usuário completo, inclusive password_hash. Uso restrito ao login.
func (r *UserRepository) FindUserByEmail(ctx context.Context, email string) (models.User, error) {
	var user models.User
	err := r.db.QueryRow(ctx,
		`SELECT id, name, email, password_hash, created_at FROM users WHERE email = $1`,
		email,
	).Scan(&user.ID, &user.Name, &user.Email, &user.PasswordHash, &user.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.User{}, ErrNotFound
	}
	if err != nil {
		return models.User{}, fmt.Errorf("find user by email: %w", err)
	}
	return user, nil
}

// FindUserByID retorna o usuário sem password_hash (o tipo de retorno não possui o campo).
func (r *UserRepository) FindUserByID(ctx context.Context, id uuid.UUID) (models.UserResponse, error) {
	var user models.UserResponse
	err := r.db.QueryRow(ctx,
		`SELECT id, name, email FROM users WHERE id = $1`,
		id,
	).Scan(&user.ID, &user.Name, &user.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.UserResponse{}, ErrNotFound
	}
	if err != nil {
		return models.UserResponse{}, fmt.Errorf("find user by id: %w", err)
	}
	return user, nil
}
