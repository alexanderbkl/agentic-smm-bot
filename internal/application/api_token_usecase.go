package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const (
	// apiTokenRandomBytes is the entropy of each raw token (hex-encoded).
	apiTokenRandomBytes = 32
	// apiTokenPrefixRandomChars is how many random hex characters (after
	// domain.APITokenPrefix) are kept in APIToken.Prefix for display.
	apiTokenPrefixRandomChars = 8
	apiTokenNameMaxLen        = 100
	// MaxAPITokensPerUser caps how many active tokens a user may hold.
	MaxAPITokensPerUser = 25
	// apiTokenLastUsedResolution throttles last_used_at writes so a busy
	// integration doesn't cause one UPDATE per request.
	apiTokenLastUsedResolution = time.Minute
)

// APITokenUseCase manages the lifecycle of personal API tokens used by
// external providers to call the REST API without a web session JWT.
type APITokenUseCase struct {
	tokens ports.APITokenRepository
	users  ports.UserRepository
	now    func() time.Time
}

func NewAPITokenUseCase(tokens ports.APITokenRepository, users ports.UserRepository) *APITokenUseCase {
	return &APITokenUseCase{tokens: tokens, users: users, now: time.Now}
}

// APITokenPrincipal is the identity an API token authenticates as.
type APITokenPrincipal struct {
	Token      domain.APIToken
	UserID     int64
	TelegramID int64
}

// CreatedAPIToken is the result of GenerateToken: the persisted token plus
// the raw secret, which is never stored and cannot be retrieved again.
type CreatedAPIToken struct {
	Token    domain.APIToken
	RawToken string
}

// HashAPIToken returns the hex-encoded SHA-256 of a raw API token.
func HashAPIToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// GenerateToken mints a new random token for userID, persists only its
// hash, and returns the raw token exactly once.
func (u *APITokenUseCase) GenerateToken(ctx context.Context, userID int64, name string, expiresAt *time.Time) (*CreatedAPIToken, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalidInput)
	}
	if utf8.RuneCountInString(name) > apiTokenNameMaxLen {
		return nil, fmt.Errorf("%w: name must be at most %d characters", ErrInvalidInput, apiTokenNameMaxLen)
	}
	if expiresAt != nil {
		if !expiresAt.After(u.now()) {
			return nil, fmt.Errorf("%w: expires_at must be in the future", ErrInvalidInput)
		}
		utc := expiresAt.UTC()
		expiresAt = &utc
	}

	existing, err := u.tokens.ListByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(existing) >= MaxAPITokensPerUser {
		return nil, fmt.Errorf("%w: at most %d API tokens are allowed; revoke one first", ErrInvalidInput, MaxAPITokensPerUser)
	}

	buf := make([]byte, apiTokenRandomBytes)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("generate api token: %w", err)
	}
	random := hex.EncodeToString(buf)
	raw := domain.APITokenPrefix + random

	token := domain.APIToken{
		UserID:    userID,
		Name:      name,
		TokenHash: HashAPIToken(raw),
		Prefix:    domain.APITokenPrefix + random[:apiTokenPrefixRandomChars],
		ExpiresAt: expiresAt,
	}
	if err := u.tokens.Create(ctx, &token); err != nil {
		return nil, err
	}
	return &CreatedAPIToken{Token: token, RawToken: raw}, nil
}

// ListTokens returns the user's tokens. TokenHash is cleared so callers
// can't accidentally expose it.
func (u *APITokenUseCase) ListTokens(ctx context.Context, userID int64) ([]domain.APIToken, error) {
	tokens, err := u.tokens.ListByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	for i := range tokens {
		tokens[i].TokenHash = ""
	}
	return tokens, nil
}

// RevokeToken permanently deletes one of the user's tokens.
func (u *APITokenUseCase) RevokeToken(ctx context.Context, userID, tokenID int64) error {
	return u.tokens.Delete(ctx, userID, tokenID)
}

// ValidateToken resolves a raw API token to the user it authenticates as,
// returning domain.ErrAPITokenNotFound for unknown/malformed tokens (or
// tokens whose owner no longer exists) and domain.ErrAPITokenExpired for
// expired ones.
func (u *APITokenUseCase) ValidateToken(ctx context.Context, raw string) (*APITokenPrincipal, error) {
	if !strings.HasPrefix(raw, domain.APITokenPrefix) || len(raw) != len(domain.APITokenPrefix)+2*apiTokenRandomBytes {
		return nil, domain.ErrAPITokenNotFound
	}
	token, err := u.tokens.GetByHash(ctx, HashAPIToken(raw))
	if err != nil {
		return nil, err
	}
	if token.IsExpired(u.now()) {
		return nil, domain.ErrAPITokenExpired
	}
	user, err := u.users.FindByID(ctx, token.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			return nil, domain.ErrAPITokenNotFound
		}
		return nil, err
	}
	token.TokenHash = ""
	return &APITokenPrincipal{Token: *token, UserID: user.ID, TelegramID: user.TelegramID}, nil
}

// TouchLastUsed records that token was just used, skipping the write when
// it was already stamped within apiTokenLastUsedResolution.
func (u *APITokenUseCase) TouchLastUsed(ctx context.Context, token *domain.APIToken) error {
	now := u.now()
	if token.LastUsedAt != nil && now.Sub(*token.LastUsedAt) < apiTokenLastUsedResolution {
		return nil
	}
	return u.tokens.UpdateLastUsed(ctx, token.ID, now)
}

// IsAPITokenAuthError reports whether err means the presented API token
// should be rejected with 401 (as opposed to an internal failure).
func IsAPITokenAuthError(err error) bool {
	return errors.Is(err, domain.ErrAPITokenNotFound) || errors.Is(err, domain.ErrAPITokenExpired)
}
