package accounts

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func testSigner(t *testing.T, key string) *tokenSigner {
	t.Helper()

	signer, err := newTokenSigner([]byte(strings.Repeat(key, MinJWTSecretLength)))
	if err != nil {
		t.Fatal(err)
	}

	return signer
}

func TestTokenSigner(t *testing.T) {
	t.Parallel()

	signer := testSigner(t, "a")
	now := time.Now()

	token, err := signer.sign("session-id", 42, now, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	sessionID, userID, err := signer.verify(token)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if sessionID != "session-id" || userID != 42 {
		t.Errorf("verify = %q, %d; want %q, 42", sessionID, userID, "session-id")
	}

	expired, err := signer.sign("session-id", 42, now.Add(-2*time.Hour), now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	parts := strings.Split(token, ".")

	tests := []struct {
		name  string
		token string
	}{
		{"empty", ""},
		{"garbage", "not-a-jwt"},
		{"expired", expired},
		{"other key", mustSign(t, testSigner(t, "b"), now)},
		{"tampered", parts[0] + "." + parts[1] + "x." + parts[2]},
		{"unsigned", parts[0] + "." + parts[1] + "."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, _, err := signer.verify(tc.token); !errors.Is(err, ErrInvalidSession) {
				t.Errorf("verify = %v, want ErrInvalidSession", err)
			}
		})
	}
}

func mustSign(t *testing.T, signer *tokenSigner, now time.Time) string {
	t.Helper()

	token, err := signer.sign("session-id", 42, now, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	return token
}

func TestNewTokenSignerShortSecret(t *testing.T) {
	t.Parallel()

	if _, err := newTokenSigner([]byte("short")); err == nil {
		t.Error("newTokenSigner accepted a short secret")
	}
}
