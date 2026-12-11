package release

import (
	"strings"
	"testing"
)

const sum = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestParse(t *testing.T) {
	asset := "asset centurion 0.2.0 darwin-arm64 locusipse/centurion v0.2.0 centurion-0.2.0-darwin-arm64.tar.gz " + sum
	for _, tc := range []struct {
		name, in, err string
	}{
		{"valid", "# c\n\nformat 1\nrelease 2026.12.0\n" + asset + "\n", ""},
		{"empty", "", "is not format 1"},
		{"other format", "format 2\nrelease 1\n", "is not format 1"},
		{"no release", "format 1\n" + asset + "\n", "no valid release name"},
		{"unsafe file", "format 1\nrelease 1\nasset c 1 p o/r v1 ../x.tar.gz " + sum + "\n", "unsafe asset line"},
		{"bad repo", "format 1\nrelease 1\nasset c 1 p o/r/x v1 x.tar.gz " + sum + "\n", "bad repository"},
		{"bad sum", "format 1\nrelease 1\nasset c 1 p o/r v1 x.tar.gz ABC\n", "bad sha256"},
		{"short line", "format 1\nrelease 1\nasset c 1 p o/r v1 x.tar.gz\n", "want 7 fields"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := Parse(strings.NewReader(tc.in))
			if tc.err == "" {
				if err != nil {
					t.Fatal(err)
				}
				if m.Release != "2026.12.0" || len(m.Assets) != 1 || m.Assets[0].Repo != "locusipse/centurion" {
					t.Fatalf("parsed %+v", m)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("got %v, want an error with %q", err, tc.err)
			}
		})
	}
}

func TestFor(t *testing.T) {
	m := Manifest{Release: "1", Assets: []Asset{
		{Component: "a", Platform: "p1"}, {Component: "b", Platform: "p2"}, {Component: "a", Platform: "p1"},
	}}
	if _, err := m.For("p3"); err == nil || !strings.Contains(err.Error(), "has nothing for p3") {
		t.Fatalf("p3: %v", err)
	}
	if _, err := m.For("p1"); err == nil || !strings.Contains(err.Error(), "lists a twice") {
		t.Fatalf("p1: %v", err)
	}
	if got, err := m.For("p2"); err != nil || len(got) != 1 {
		t.Fatalf("p2: %v %v", got, err)
	}
}

func TestParseSums(t *testing.T) {
	sums, err := ParseSums(strings.NewReader(sum + "  a\n" + sum + " *b\n"))
	if err != nil || sums["a"] != sum || sums["b"] != sum {
		t.Fatalf("%v %v", sums, err)
	}
	for _, bad := range []string{"xyz  a\n", sum + "  a\n" + sum + "  a\n", sum + "\n"} {
		if _, err := ParseSums(strings.NewReader(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
