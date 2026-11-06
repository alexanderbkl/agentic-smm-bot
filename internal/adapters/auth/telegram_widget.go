package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Telegram Login Widget verification, see
// https://core.telegram.org/widgets/login#checking-authorization

var (
	ErrTelegramAuthInvalid = errors.New("invalid telegram login data")
	ErrTelegramAuthExpired = errors.New("telegram login data has expired")
)

// TelegramWidgetMaxAge bounds how old the widget's auth_date may be, limiting
// replay of a captured payload.
const TelegramWidgetMaxAge = time.Hour

// VerifyTelegramWidget validates the signed payload sent by the Telegram Login
// Widget and returns the authenticated Telegram user ID. fields holds every
// field received (including "hash"), with values already stringified.
func VerifyTelegramWidget(botToken string, fields map[string]string, now time.Time) (int64, error) {
	if botToken == "" {
		return 0, fmt.Errorf("%w: bot token not configured", ErrTelegramAuthInvalid)
	}
	hash := fields["hash"]
	if hash == "" {
		return 0, fmt.Errorf("%w: missing hash", ErrTelegramAuthInvalid)
	}

	keys := make([]string, 0, len(fields))
	for k := range fields {
		if k != "hash" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	lines := make([]string, len(keys))
	for i, k := range keys {
		lines[i] = k + "=" + fields[k]
	}

	secret := sha256.Sum256([]byte(botToken))
	mac := hmac.New(sha256.New, secret[:])
	mac.Write([]byte(strings.Join(lines, "\n")))
	want := mac.Sum(nil)

	got, err := hex.DecodeString(hash)
	if err != nil || !hmac.Equal(got, want) {
		return 0, fmt.Errorf("%w: signature mismatch", ErrTelegramAuthInvalid)
	}

	authDate, err := strconv.ParseInt(fields["auth_date"], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: bad auth_date", ErrTelegramAuthInvalid)
	}
	age := now.Sub(time.Unix(authDate, 0))
	if age > TelegramWidgetMaxAge || age < -5*time.Minute {
		return 0, ErrTelegramAuthExpired
	}

	id, err := strconv.ParseInt(fields["id"], 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%w: bad id", ErrTelegramAuthInvalid)
	}
	return id, nil
}
