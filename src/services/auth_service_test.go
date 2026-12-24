package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"

	"go.mongodb.org/mongo-driver/v2/bson"
	"golang.org/x/crypto/bcrypt"
)

const testSecret = "segredo-de-teste-com-mais-de-32-bytes!!"

var testNow = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

type fakeAuthUsers struct {
	byEmail map[string]models.User
}

func (f *fakeAuthUsers) FindUserByEmail(_ context.Context, email string) (models.User, error) {
	u, ok := f.byEmail[email]
	if !ok {
		return models.User{}, repositories.ErrNotFound
	}
	return u, nil
}

func (f *fakeAuthUsers) FindUserByID(_ context.Context, id bson.ObjectID) (models.UserResponse, error) {
	for _, u := range f.byEmail {
		if u.ID == id {
			return models.UserResponse{ID: u.ID, Name: u.Name, Email: u.Email}, nil
		}
	}
	return models.UserResponse{}, repositories.ErrNotFound
}

type fakeRefreshStore struct {
	tokens map[string]models.RefreshToken // por hash
	// forceRevokeLost simula outra requisição vencendo a corrida de rotação.
	forceRevokeLost bool
}

func (f *fakeRefreshStore) Insert(_ context.Context, t models.RefreshToken) error {
	t.ID = bson.NewObjectID()
	f.tokens[t.TokenHash] = t
	return nil
}

func (f *fakeRefreshStore) FindByHash(_ context.Context, hash string) (models.RefreshToken, error) {
	t, ok := f.tokens[hash]
	if !ok {
		return models.RefreshToken{}, repositories.ErrNotFound
	}
	return t, nil
}

func (f *fakeRefreshStore) RevokeIfActive(_ context.Context, id bson.ObjectID, at time.Time) (bool, error) {
	if f.forceRevokeLost {
		return false, nil
	}
	for hash, t := range f.tokens {
		if t.ID == id && t.RevokedAt == nil {
			t.RevokedAt = &at
			f.tokens[hash] = t
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeRefreshStore) RevokeFamily(_ context.Context, familyID bson.ObjectID, at time.Time) error {
	for hash, t := range f.tokens {
		if t.FamilyID == familyID && t.RevokedAt == nil {
			t.RevokedAt = &at
			f.tokens[hash] = t
		}
	}
	return nil
}

type authFixture struct {
	svc      *AuthService
	tokens   *TokenService
	refresh  *fakeRefreshStore
	userID   bson.ObjectID
	password string
	clock    *time.Time
}

func newAuthFixture(t *testing.T) *authFixture {
	t.Helper()
	const password = "senha12345"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	userID := bson.NewObjectID()
	users := &fakeAuthUsers{byEmail: map[string]models.User{
		"ana@example.com": {ID: userID, Name: "Ana", Email: "ana@example.com", PasswordHash: string(hash)},
	}}
	refresh := &fakeRefreshStore{tokens: map[string]models.RefreshToken{}}
	tokens := NewTokenService(testSecret)

	clock := testNow
	tokens.now = func() time.Time { return clock }
	svc, err := NewAuthService(users, refresh, tokens)
	if err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return clock }
	return &authFixture{svc: svc, tokens: tokens, refresh: refresh, userID: userID, password: password, clock: &clock}
}

func TestLoginRejectsBadCredentialsWithSameError(t *testing.T) {
	f := newAuthFixture(t)
	ctx := context.Background()

	if _, err := f.svc.Login(ctx, "ana@example.com", "errada-errada"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("senha errada: erro = %v", err)
	}
	if _, err := f.svc.Login(ctx, "naoexiste@example.com", f.password); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("e-mail inexistente: erro = %v", err)
	}
}

func TestLoginIssuesAccessTokenForUser(t *testing.T) {
	f := newAuthFixture(t)

	tokens, err := f.svc.Login(context.Background(), "  ANA@example.com ", f.password)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	id, err := f.tokens.ParseAccess(tokens.AccessToken)
	if err != nil || id != f.userID {
		t.Fatalf("ParseAccess = %v, %v; esperado %v", id, err, f.userID)
	}
	if tokens.RefreshToken == "" {
		t.Fatal("refresh token vazio")
	}
}

func TestRefreshRotatesAndRevokesFamilyOnReuse(t *testing.T) {
	f := newAuthFixture(t)
	ctx := context.Background()

	first, err := f.svc.Login(ctx, "ana@example.com", f.password)
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.svc.Refresh(ctx, first.RefreshToken)
	if err != nil {
		t.Fatalf("primeiro refresh: %v", err)
	}
	if second.RefreshToken == first.RefreshToken {
		t.Fatal("refresh não rotacionou o token")
	}

	// Reapresentar o token antigo é reuso: a sessão inteira cai, inclusive o token novo.
	if _, err := f.svc.Refresh(ctx, first.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("reuso: erro = %v", err)
	}
	if _, err := f.svc.Refresh(ctx, second.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("token da família após reuso ainda válido: erro = %v", err)
	}
}

func TestRefreshLostRaceRevokesSession(t *testing.T) {
	f := newAuthFixture(t)
	ctx := context.Background()

	first, err := f.svc.Login(ctx, "ana@example.com", f.password)
	if err != nil {
		t.Fatal(err)
	}
	f.refresh.forceRevokeLost = true
	if _, err := f.svc.Refresh(ctx, first.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("corrida perdida: erro = %v", err)
	}
	f.refresh.forceRevokeLost = false
	if _, err := f.svc.Refresh(ctx, first.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("token após corrida ainda válido: erro = %v", err)
	}
}

func TestRefreshRejectsExpiredToken(t *testing.T) {
	f := newAuthFixture(t)
	ctx := context.Background()

	first, err := f.svc.Login(ctx, "ana@example.com", f.password)
	if err != nil {
		t.Fatal(err)
	}
	*f.clock = testNow.Add(refreshTokenTTL)
	if _, err := f.svc.Refresh(ctx, first.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("token expirado: erro = %v", err)
	}
}

func TestRefreshRejectsEmptyAndUnknownToken(t *testing.T) {
	f := newAuthFixture(t)
	for _, raw := range []string{"", "nao-existe"} {
		if _, err := f.svc.Refresh(context.Background(), raw); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Fatalf("Refresh(%q): erro = %v", raw, err)
		}
	}
}

func TestLogoutRevokesSession(t *testing.T) {
	f := newAuthFixture(t)
	ctx := context.Background()

	first, err := f.svc.Login(ctx, "ana@example.com", f.password)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Logout(ctx, first.RefreshToken); err != nil {
		t.Fatalf("logout: %v", err)
	}
	if _, err := f.svc.Refresh(ctx, first.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("refresh após logout: erro = %v", err)
	}
	if err := f.svc.Logout(ctx, "desconhecido"); err != nil {
		t.Fatalf("logout de token desconhecido deve ser silencioso: %v", err)
	}
}

func TestParseAccessRejectsInvalidTokens(t *testing.T) {
	f := newAuthFixture(t)
	valid, err := f.tokens.IssueAccess(f.userID, testNow)
	if err != nil {
		t.Fatal(err)
	}
	other := NewTokenService("outro-segredo-com-mais-de-32-bytes-aaaa")
	forged, err := other.IssueAccess(f.userID, testNow)
	if err != nil {
		t.Fatal(err)
	}

	cases := map[string]string{
		"assinatura de outra chave": forged,
		"lixo":                      "abc.def.ghi",
	}
	for name, raw := range cases {
		if _, err := f.tokens.ParseAccess(raw); !errors.Is(err, ErrInvalidAccessToken) {
			t.Fatalf("%s: erro = %v", name, err)
		}
	}

	if _, err := f.tokens.ParseAccess(valid); err != nil {
		t.Fatalf("token válido rejeitado: %v", err)
	}
	f.tokens.now = func() time.Time { return testNow.Add(AccessTokenTTL + time.Second) }
	if _, err := f.tokens.ParseAccess(valid); !errors.Is(err, ErrInvalidAccessToken) {
		t.Fatalf("token expirado aceito: erro = %v", err)
	}
}
