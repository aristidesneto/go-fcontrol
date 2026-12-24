package services

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	AccessTokenTTL = 15 * time.Minute
	tokenIssuer    = "fcontrol-api"
	tokenAudience  = "fcontrol-web"
)

var ErrInvalidAccessToken = errors.New("invalid access token")

// TokenService emite e valida access tokens JWT HS256.
type TokenService struct {
	secret []byte
	now    func() time.Time
}

func NewTokenService(secret string) *TokenService {
	return &TokenService{secret: []byte(secret), now: time.Now}
}

func (s *TokenService) IssueAccess(userID bson.ObjectID, now time.Time) (string, error) {
	claims := jwt.RegisteredClaims{
		Subject:   userID.Hex(),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(AccessTokenTTL)),
		Issuer:    tokenIssuer,
		Audience:  jwt.ClaimStrings{tokenAudience},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
}

// ParseAccess valida assinatura, algoritmo, emissor, audiência e expiração, e devolve o user_id (sub).
func (s *TokenService) ParseAccess(raw string) (bson.ObjectID, error) {
	claims := &jwt.RegisteredClaims{}
	_, err := jwt.ParseWithClaims(raw, claims,
		func(*jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(tokenIssuer),
		jwt.WithAudience(tokenAudience),
		jwt.WithIssuedAt(),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(s.now),
	)
	if err != nil {
		return bson.ObjectID{}, ErrInvalidAccessToken
	}

	id, err := bson.ObjectIDFromHex(claims.Subject)
	if err != nil {
		return bson.ObjectID{}, ErrInvalidAccessToken
	}
	return id, nil
}
