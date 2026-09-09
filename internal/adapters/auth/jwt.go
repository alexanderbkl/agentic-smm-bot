// Package auth implements the web frontend's JWT issuance/verification
// (internal/adapters/httpapi's authentication layer): a short-lived signed
// token issued after a one-time Telegram-generated login link is redeemed
// (see application.WebUseCase.ExchangeLoginToken), carrying the
// authenticated user's internal ID and Telegram ID as claims so every
// subsequent API call can be scoped to that user without hitting Postgres
// on every request.
package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// AccessTokenValidity is how long an issued JWT remains valid before the
// web frontend must re-authenticate (via a fresh one-time login link).
const AccessTokenValidity = 24 * time.Hour

// ErrInvalidToken is returned by Verify when tokenString is malformed,
// expired, or signed with a different secret.
var ErrInvalidToken = errors.New("invalid or expired token")

// Claims are the JWT claims issued for an authenticated web session. Subject
// (the JWT "sub" claim) is the user's telegram_id, per the spec's "issue a
// token... returning the telegram_id as the primary subject claim".
type Claims struct {
	jwt.RegisteredClaims
	// UserID is the internal users.id, used to scope every ports
	// repository call (ownership checks in application.WebUseCase).
	UserID int64 `json:"user_id"`
	// TelegramID mirrors Subject as a typed field for convenience on the
	// call site (Subject is a string per the JWT spec).
	TelegramID int64 `json:"telegram_id"`
}

// TokenIssuer issues and verifies HMAC-SHA256-signed JWTs for the web
// frontend using a single shared secret (JWT_SECRET).
type TokenIssuer struct {
	secret []byte
}

func NewTokenIssuer(secret string) *TokenIssuer {
	return &TokenIssuer{secret: []byte(secret)}
}

// Issue returns a signed JWT for the given user, valid for
// AccessTokenValidity.
func (i *TokenIssuer) Issue(userID, telegramID int64) (token string, expiresAt time.Time, err error) {
	expiresAt = time.Now().Add(AccessTokenValidity)
	claims := Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   fmt.Sprintf("%d", telegramID),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
		UserID:     userID,
		TelegramID: telegramID,
	}

	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(i.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign jwt: %w", err)
	}
	return signed, expiresAt, nil
}

// Verify parses and validates tokenString, returning its claims.
func (i *TokenIssuer) Verify(tokenString string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return i.secret, nil
	})
	if err != nil || !token.Valid {
		return nil, ErrInvalidToken
	}
	return claims, nil
}
