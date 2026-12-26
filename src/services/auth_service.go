package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

const (
	refreshTokenTTL   = 30 * 24 * time.Hour
	refreshTokenBytes = 32
	dummyPassword     = "senha-fictícia-para-tempo-constante"
)

var (
	ErrInvalidCredentials  = errors.New("invalid credentials")
	ErrInvalidRefreshToken = errors.New("invalid refresh token")
	ErrUserNotFound        = errors.New("user not found")
)

// AuthTokens é o resultado de login e refresh. O refresh token só existe em claro aqui,
// para ser enviado ao cliente em cookie HttpOnly; no banco fica apenas o hash.
type AuthTokens struct {
	AccessToken  string
	RefreshToken string
}

type authUserStore interface {
	FindUserByEmail(ctx context.Context, email string) (models.User, error)
	FindUserByID(ctx context.Context, id uuid.UUID) (models.UserResponse, error)
}

type refreshTokenStore interface {
	Insert(ctx context.Context, token models.RefreshToken) error
	FindByHash(ctx context.Context, hash string) (models.RefreshToken, error)
	RevokeIfActive(ctx context.Context, id uuid.UUID, at time.Time) (bool, error)
	RevokeFamily(ctx context.Context, familyID uuid.UUID, at time.Time) error
}

type AuthService struct {
	users     authUserStore
	refresh   refreshTokenStore
	tokens    *TokenService
	dummyHash []byte
	now       func() time.Time
}

func NewAuthService(users authUserStore, refresh refreshTokenStore, tokens *TokenService) (*AuthService, error) {
	// Hash usado quando o e-mail não existe, para o login gastar o mesmo tempo de bcrypt.
	dummyHash, err := bcrypt.GenerateFromPassword([]byte(dummyPassword), bcryptCost)
	if err != nil {
		return nil, fmt.Errorf("generate dummy hash: %w", err)
	}
	return &AuthService{
		users:     users,
		refresh:   refresh,
		tokens:    tokens,
		dummyHash: dummyHash,
		now:       time.Now,
	}, nil
}

func (s *AuthService) Login(ctx context.Context, email, password string) (AuthTokens, error) {
	user, err := s.users.FindUserByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, repositories.ErrNotFound) {
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
		return AuthTokens{}, ErrInvalidCredentials
	}
	if err != nil {
		return AuthTokens{}, fmt.Errorf("find user by email: %w", err)
	}

	err = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return AuthTokens{}, ErrInvalidCredentials
	}
	if err != nil {
		return AuthTokens{}, fmt.Errorf("compare password: %w", err)
	}

	familyID, err := uuid.NewV7()
	if err != nil {
		return AuthTokens{}, fmt.Errorf("generate family id: %w", err)
	}
	now := s.now()
	return s.issue(ctx, user.ID, familyID, now)
}

// Refresh rotaciona o refresh token: o atual é revogado e um novo é emitido na mesma família.
// Reapresentar um token já revogado revoga a família inteira (possível roubo).
func (s *AuthService) Refresh(ctx context.Context, raw string) (AuthTokens, error) {
	if raw == "" {
		return AuthTokens{}, ErrInvalidRefreshToken
	}

	stored, err := s.refresh.FindByHash(ctx, hashRefreshToken(raw))
	if errors.Is(err, repositories.ErrNotFound) {
		return AuthTokens{}, ErrInvalidRefreshToken
	}
	if err != nil {
		return AuthTokens{}, fmt.Errorf("find refresh token: %w", err)
	}

	now := s.now()
	if stored.RevokedAt != nil {
		if err := s.revokeFamily(ctx, stored.FamilyID, now); err != nil {
			return AuthTokens{}, err
		}
		slog.Warn("Refresh token reuse detected, session revoked", "user_id", stored.UserID.String())
		return AuthTokens{}, ErrInvalidRefreshToken
	}
	if !now.Before(stored.ExpiresAt) {
		return AuthTokens{}, ErrInvalidRefreshToken
	}

	revoked, err := s.refresh.RevokeIfActive(ctx, stored.ID, now)
	if err != nil {
		return AuthTokens{}, fmt.Errorf("revoke refresh token: %w", err)
	}
	if !revoked {
		// Outra requisição rotacionou o mesmo token entre a leitura e a escrita.
		if err := s.revokeFamily(ctx, stored.FamilyID, now); err != nil {
			return AuthTokens{}, err
		}
		return AuthTokens{}, ErrInvalidRefreshToken
	}

	return s.issue(ctx, stored.UserID, stored.FamilyID, now)
}

// Logout revoga a sessão do refresh token informado. Token desconhecido não é erro.
func (s *AuthService) Logout(ctx context.Context, raw string) error {
	if raw == "" {
		return nil
	}

	stored, err := s.refresh.FindByHash(ctx, hashRefreshToken(raw))
	if errors.Is(err, repositories.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find refresh token: %w", err)
	}
	return s.revokeFamily(ctx, stored.FamilyID, s.now())
}

// Me devolve o usuário autenticado. Usuário removido após o login vira ErrUserNotFound.
func (s *AuthService) Me(ctx context.Context, userID uuid.UUID) (models.UserResponse, error) {
	user, err := s.users.FindUserByID(ctx, userID)
	if errors.Is(err, repositories.ErrNotFound) {
		return models.UserResponse{}, ErrUserNotFound
	}
	if err != nil {
		return models.UserResponse{}, fmt.Errorf("find user by id: %w", err)
	}
	user.Initials = models.Initials(user.Name)
	return user, nil
}

func (s *AuthService) issue(ctx context.Context, userID, familyID uuid.UUID, now time.Time) (AuthTokens, error) {
	access, err := s.tokens.IssueAccess(userID, now)
	if err != nil {
		return AuthTokens{}, fmt.Errorf("sign access token: %w", err)
	}

	raw, err := newRefreshToken()
	if err != nil {
		return AuthTokens{}, err
	}

	id, err := uuid.NewV7()
	if err != nil {
		return AuthTokens{}, fmt.Errorf("generate refresh token id: %w", err)
	}

	err = s.refresh.Insert(ctx, models.RefreshToken{
		ID:        id,
		UserID:    userID,
		FamilyID:  familyID,
		TokenHash: hashRefreshToken(raw),
		ExpiresAt: now.Add(refreshTokenTTL),
		CreatedAt: now,
	})
	if err != nil {
		return AuthTokens{}, fmt.Errorf("store refresh token: %w", err)
	}

	return AuthTokens{AccessToken: access, RefreshToken: raw}, nil
}

func (s *AuthService) revokeFamily(ctx context.Context, familyID uuid.UUID, at time.Time) error {
	if err := s.refresh.RevokeFamily(ctx, familyID, at); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

func newRefreshToken() (string, error) {
	buf := make([]byte, refreshTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate refresh token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashRefreshToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
