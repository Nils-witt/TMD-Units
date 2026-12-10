package oidc

import (
	"crypto/sha256"
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func TestParseGroups(t *testing.T) {
	t.Parallel()

	tests := []struct {
		raw     string
		want    []string
		wantErr bool
	}{
		{`["a","b"]`, []string{"a", "b"}, false},
		{`[]`, []string{}, false},
		{`"a"`, []string{"a"}, false},
		{`["b","a","b",""]`, []string{"a", "b"}, false},
		{`null`, []string{}, false},
		{`42`, nil, true},
		{`[1]`, nil, true},
	}
	for _, tc := range tests {
		got, err := parseGroups(json.RawMessage(tc.raw))
		if (err != nil) != tc.wantErr || !slices.Equal(got, tc.want) || (!tc.wantErr && got == nil) {
			t.Errorf("parseGroups(%s) = %q, %v; want %q, error %v", tc.raw, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestAccessTokenCacheExpiry(t *testing.T) {
	t.Parallel()

	a := &AccessTokens{cache: map[[sha256.Size]byte]Cached{}}
	short, long := sha256.Sum256([]byte("short")), sha256.Sum256([]byte("long"))
	a.Remember(short, 1, Identity{}, time.Now().Add(-time.Second))
	a.Remember(long, 2, Identity{Subject: "s"}, time.Now().Add(time.Hour))

	if _, ok := a.Cached(short); ok {
		t.Error("entry outlived its token")
	}

	if e, ok := a.Cached(long); !ok || e.UserID != 2 || e.Identity.Subject != "s" {
		t.Errorf("cached = %+v, %t; want user 2 with subject s", e, ok)
	}

	if e := a.cache[long]; time.Until(e.expires) > accessTokenCacheTTL {
		t.Errorf("entry expires in %s, want at most %s", time.Until(e.expires), accessTokenCacheTTL)
	}
}
