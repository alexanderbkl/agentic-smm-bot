package httpapi_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func signWidget(botToken string, id int64, authDate time.Time) string {
	fields := fmt.Sprintf("auth_date=%d\nfirst_name=Ada\nid=%d", authDate.Unix(), id)
	secret := sha256.Sum256([]byte(botToken))
	mac := hmac.New(sha256.New, secret[:])
	mac.Write([]byte(fields))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestAuthTelegramWidget(t *testing.T) {
	server, _, _, _ := newTestServer(t)
	server.SetTelegramLogin("bot-token")
	ts := httptest.NewServer(server.Handler())
	defer ts.Close()

	post := func(id int64, authDate time.Time, hash string) int {
		body := fmt.Sprintf(`{"id":%d,"first_name":"Ada","auth_date":%s,"hash":%q}`, id, strconv.FormatInt(authDate.Unix(), 10), hash)
		resp, err := http.Post(ts.URL+"/api/v1/auth/telegram", "application/json", bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}

	now := time.Now()
	if got := post(555, now, signWidget("bot-token", 555, now)); got != http.StatusOK {
		t.Fatalf("valid login: got %d", got)
	}
	if got := post(555, now, signWidget("other-token", 555, now)); got != http.StatusUnauthorized {
		t.Fatalf("bad signature: got %d", got)
	}
	old := now.Add(-2 * time.Hour)
	if got := post(555, old, signWidget("bot-token", 555, old)); got != http.StatusUnauthorized {
		t.Fatalf("expired: got %d", got)
	}
	if got := post(999, now, signWidget("bot-token", 999, now)); got != http.StatusUnauthorized {
		t.Fatalf("unknown user: got %d", got)
	}
}
