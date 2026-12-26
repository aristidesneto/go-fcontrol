package repositories

import (
	"context"
	"errors"
	"go-fcontrol-api/src/models"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Requer TEST_DATABASE_URL apontando para um PostgreSQL com as migrations aplicadas (make migrate-up).
func newTestUserRepo(t *testing.T) (*UserRepository, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL não definido")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return NewUserRepository(pool), pool
}

func newTestUser(t *testing.T) models.User {
	t.Helper()
	id := uuid.New()
	return models.User{
		ID:           id,
		Name:         "Teste",
		Email:        id.String() + "@example.com",
		PasswordHash: "hash-teste",
		CreatedAt:    time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC),
	}
}

func TestUserRepositoryCreateAndFind(t *testing.T) {
	repo, pool := newTestUserRepo(t)
	ctx := context.Background()
	user := newTestUser(t)
	t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, user.ID.String()) })

	if err := repo.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	byEmail, err := repo.FindUserByEmail(ctx, user.Email)
	if err != nil {
		t.Fatalf("FindUserByEmail: %v", err)
	}
	if byEmail.ID != user.ID || byEmail.PasswordHash != user.PasswordHash || !byEmail.CreatedAt.Equal(user.CreatedAt) {
		t.Fatalf("FindUserByEmail = %+v, esperado %+v", byEmail, user)
	}

	byID, err := repo.FindUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("FindUserByID: %v", err)
	}
	if byID.ID != user.ID || byID.Email != user.Email || byID.Name != user.Name {
		t.Fatalf("FindUserByID = %+v, esperado dados de %+v", byID, user)
	}
}

func TestUserRepositoryDuplicateEmail(t *testing.T) {
	repo, pool := newTestUserRepo(t)
	ctx := context.Background()
	first := newTestUser(t)
	second := newTestUser(t)
	second.Email = first.Email
	t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, first.ID.String()) })

	if err := repo.CreateUser(ctx, first); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := repo.CreateUser(ctx, second); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("esperado ErrEmailTaken, veio %v", err)
	}
}

func TestUserRepositoryNotFound(t *testing.T) {
	repo, _ := newTestUserRepo(t)
	ctx := context.Background()

	if _, err := repo.FindUserByEmail(ctx, "inexistente@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("FindUserByEmail: esperado ErrNotFound, veio %v", err)
	}
	if _, err := repo.FindUserByID(ctx, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("FindUserByID: esperado ErrNotFound, veio %v", err)
	}
}
