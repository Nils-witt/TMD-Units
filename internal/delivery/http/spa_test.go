package http

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSPAHandler(t *testing.T) {
	t.Parallel()

	js := strings.Repeat("console.log('hello');\n", 200)
	dist := fstest.MapFS{
		"index.html":                     {Data: []byte("<!doctype html><div id=root></div>" + strings.Repeat(" ", 200))},
		"assets/app-1.js":                {Data: []byte(js)},
		"assets/maplibre-gl-worker-1.js": {Data: []byte(js)},
		"assets/logo.png":                {Data: []byte("\x89PNG not really")},
	}
	h := spaHandler(dist)

	// The recorder's body is already in memory: returning the recorder
	// leaves no response body to close.
	do := func(t *testing.T, path string, header map[string]string) *httptest.ResponseRecorder {
		t.Helper()

		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		for k, v := range header {
			req.Header.Set(k, v)
		}

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		return rec
	}

	t.Run("gzips compressible asset when accepted", func(t *testing.T) {
		t.Parallel()

		res := do(t, "/assets/app-1.js", map[string]string{headerAcceptEncoding: "br, gzip"})
		if res.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", res.Header().Get("Content-Encoding"))
		}

		if ct := res.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
			t.Errorf("Content-Type = %q, want text/javascript", ct)
		}

		if !strings.Contains(res.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("Cache-Control = %q, want immutable", res.Header().Get("Cache-Control"))
		}

		zr, err := gzip.NewReader(res.Body)
		if err != nil {
			t.Fatal(err)
		}

		body, _ := io.ReadAll(zr)
		if string(body) != js {
			t.Error("decompressed body does not match original")
		}
	})

	t.Run("serves identity when gzip not accepted", func(t *testing.T) {
		t.Parallel()

		for _, ae := range []string{"", "gzip;q=0", "br"} {
			res := do(t, "/assets/app-1.js", map[string]string{headerAcceptEncoding: ae})

			body := res.Body.String()
			if res.Header().Get("Content-Encoding") != "" || body != js {
				t.Errorf("Accept-Encoding %q: got encoded or wrong body", ae)
			}

			if res.Header().Get("Vary") != headerAcceptEncoding {
				t.Errorf("Accept-Encoding %q: missing Vary header", ae)
			}
		}
	})

	t.Run("does not gzip binary files", func(t *testing.T) {
		t.Parallel()

		res := do(t, "/assets/logo.png", map[string]string{headerAcceptEncoding: "gzip"})
		if res.Header().Get("Content-Encoding") != "" {
			t.Error("png should not be gzipped")
		}
	})

	t.Run("index.html revalidates with 304", func(t *testing.T) {
		t.Parallel()

		for _, ae := range []string{"gzip", ""} {
			first := do(t, "/some/route", map[string]string{headerAcceptEncoding: ae})

			etag := first.Header().Get("ETag")
			if etag == "" {
				t.Fatalf("Accept-Encoding %q: missing ETag", ae)
			}

			second := do(t, "/some/route", map[string]string{headerAcceptEncoding: ae, "If-None-Match": etag})
			if second.Code != http.StatusNotModified {
				t.Errorf("Accept-Encoding %q: status = %d, want 304", ae, second.Code)
			}
		}
	})

	t.Run("worker script revalidates", func(t *testing.T) {
		t.Parallel()

		// The worker keeps the Content-Security-Policy of its script's
		// response, which changes with the map style setting.
		first := do(t, "/assets/maplibre-gl-worker-1.js", nil)
		if cc := first.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("Cache-Control = %q, want no-cache", cc)
		}

		second := do(t, "/assets/maplibre-gl-worker-1.js", map[string]string{"If-None-Match": first.Header().Get("ETag")})
		if second.Code != http.StatusNotModified {
			t.Errorf("status = %d, want 304", second.Code)
		}
	})

	t.Run("missing asset is 404", func(t *testing.T) {
		t.Parallel()

		if res := do(t, "/assets/missing.js", nil); res.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", res.Code)
		}
	})
}
