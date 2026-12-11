// Package fetch downloads release assets from a local directory or from
// GitHub releases, with a token when there is one.
package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Source is where an installation's releases come from.
type Source interface {
	// Fetch writes FILE of release TAG of REPO to dest and returns its
	// SHA-256. An empty tag means the latest release.
	Fetch(ctx context.Context, repo, tag, file, dest string) (string, error)
	// String is the source as manifest.json records it.
	String() string
}

// Dir reads every file from one directory, whatever the repository or tag.
type Dir struct{ Path string }

// Fetch copies Path/file to dest.
func (d Dir) Fetch(_ context.Context, _, _, file, dest string) (string, error) {
	src := filepath.Join(d.Path, file)
	in, err := os.Open(src)
	if err != nil {
		return "", fmt.Errorf("%s not found: %w", src, err)
	}
	defer in.Close()
	return save(in, dest)
}

func (d Dir) String() string { return "dir:" + d.Path }

// GitHub downloads from the releases of GitHub repositories. Installer is
// the installer's repository (owner/name), recorded as the source.
type GitHub struct {
	Installer string
	Token     string       // empty: public release URLs
	API       string       // default https://api.github.com
	Web       string       // default https://github.com
	Client    *http.Client // default: one with a timeout
	Timeout   time.Duration
}

func (g GitHub) String() string { return "github:" + g.Installer }

// Parse turns a manifest.json source ("dir:<path>" or "github:<repo>") back
// into a Source.
func Parse(source, token string) (Source, error) {
	switch {
	case strings.HasPrefix(source, "dir:"):
		p := strings.TrimPrefix(source, "dir:")
		if !filepath.IsAbs(p) {
			return nil, fmt.Errorf("source directory is not absolute: %s", p)
		}
		return Dir{Path: p}, nil
	case strings.HasPrefix(source, "github:"):
		return GitHub{Installer: strings.TrimPrefix(source, "github:"), Token: token}, nil
	}
	return nil, fmt.Errorf("unknown source in manifest.json: %q", source)
}

// Token finds a GitHub token: GH_TOKEN, GITHUB_TOKEN, then `gh auth token`
// when gh is installed. It returns "" when there is none.
func Token(ctx context.Context) string {
	for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if t := strings.TrimSpace(os.Getenv(k)); t != "" {
			return t
		}
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gh", "auth", "token").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Fetch downloads one asset. With a token it goes through the API, which
// also serves private repositories; without one, through public URLs.
func (g GitHub) Fetch(ctx context.Context, repo, tag, file, dest string) (string, error) {
	timeout := g.Timeout
	if timeout == 0 {
		timeout = 15 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	where := repo + " " + tag
	if tag == "" {
		where = "the latest " + repo + " release"
	}
	sum, err := g.fetch(ctx, repo, tag, file, dest)
	if err != nil {
		if g.Token == "" {
			return "", fmt.Errorf("could not download %s from %s (private repositories need a token: run 'gh auth login' or set GH_TOKEN): %w", file, where, err)
		}
		return "", fmt.Errorf("could not download %s from %s: %w", file, where, err)
	}
	return sum, nil
}

func (g GitHub) fetch(ctx context.Context, repo, tag, file, dest string) (string, error) {
	client := g.Client
	if client == nil {
		client = &http.Client{}
	}
	if g.Token == "" {
		web := strings.TrimSuffix(or(g.Web, "https://github.com"), "/")
		u := fmt.Sprintf("%s/%s/releases/download/%s/%s", web, repo, url.PathEscape(tag), url.PathEscape(file))
		if tag == "" {
			u = fmt.Sprintf("%s/%s/releases/latest/download/%s", web, repo, url.PathEscape(file))
		}
		return g.get(ctx, client, u, "", dest)
	}
	api := strings.TrimSuffix(or(g.API, "https://api.github.com"), "/")
	u := fmt.Sprintf("%s/repos/%s/releases/tags/%s", api, repo, url.PathEscape(tag))
	if tag == "" {
		u = fmt.Sprintf("%s/repos/%s/releases/latest", api, repo)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	g.headers(req, "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	var rel struct {
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", fmt.Errorf("parse release: %w", err)
	}
	for _, a := range rel.Assets {
		if a.Name == file {
			return g.get(ctx, client, a.URL, "application/octet-stream", dest)
		}
	}
	return "", fmt.Errorf("the release has no asset %s", file)
}

func (g GitHub) headers(req *http.Request, accept string) {
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "centurion-update")
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	}
}

// get downloads u to dest. Go's client drops the Authorization header when
// a redirect leaves the API's host, so the token never reaches the
// storage host an asset redirects to.
func (g GitHub) get(ctx context.Context, client *http.Client, u, accept, dest string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	g.headers(req, or(accept, "*/*"))
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	return save(resp.Body, dest)
}

// save writes r to dest and returns its SHA-256. A partial file is removed.
func save(r io.Reader, dest string) (string, error) {
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dest)
		return "", errors.Join(fmt.Errorf("write %s", dest), err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// SHA256 returns the SHA-256 of a file.
func SHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hash %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
