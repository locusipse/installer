package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func digest(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func TestGitHubWithToken(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no token", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/repos/o/r/releases/tags/v1", "/repos/o/r/releases/latest":
			fmt.Fprintf(w, `{"assets":[{"name":"f.tgz","url":"%s/assets/7"}]}`, srv.URL)
		case "/assets/7":
			if r.Header.Get("Accept") != "application/octet-stream" {
				http.Error(w, "accept", http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, "payload")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	g := GitHub{Installer: "o/r", Token: "tok", API: srv.URL}
	for _, tag := range []string{"v1", ""} {
		t.Run("tag "+tag, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "f.tgz")
			got, err := g.Fetch(context.Background(), "o/r", tag, "f.tgz", dest)
			if err != nil {
				t.Fatal(err)
			}
			if got != digest("payload") {
				t.Fatalf("sum %s", got)
			}
		})
	}
	t.Run("missing asset", func(t *testing.T) {
		_, err := g.Fetch(context.Background(), "o/r", "v1", "other", filepath.Join(t.TempDir(), "x"))
		if err == nil || !strings.Contains(err.Error(), "has no asset other") {
			t.Fatal(err)
		}
	})
}

func TestGitHubPublic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			http.Error(w, "unexpected token", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/o/r/releases/download/v1/f", "/o/r/releases/latest/download/f":
			fmt.Fprint(w, "public")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	g := GitHub{Installer: "o/r", Web: srv.URL}
	dir := t.TempDir()
	if got, err := g.Fetch(context.Background(), "o/r", "v1", "f", filepath.Join(dir, "f")); err != nil || got != digest("public") {
		t.Fatalf("%s %v", got, err)
	}
	_, err := g.Fetch(context.Background(), "o/r", "v2", "f", filepath.Join(dir, "g"))
	if err == nil || !strings.Contains(err.Error(), "private repositories need a token") {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "g")); err == nil {
		t.Fatal("a failed download left a file")
	}
}

func TestParse(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"dir:/x", "dir:/x"}, {"github:o/r", "github:o/r"},
	} {
		s, err := Parse(tc.in, "")
		if err != nil || s.String() != tc.want {
			t.Errorf("%s: %v %v", tc.in, s, err)
		}
	}
	for _, bad := range []string{"dir:rel", "ftp:x", ""} {
		if _, err := Parse(bad, ""); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
