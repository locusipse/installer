package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/locusipse/installer/internal/fetch"
)

func TestRunExitCodes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		code   int
		stdout string
		stderr string
	}{
		{"version", []string{"--version"}, ExitOK, "v-test", ""},
		{"help", []string{"--help"}, ExitOK, "Exit codes:", ""},
		{"unknown command", []string{"frobnicate"}, ExitUsage, "", "unknown command: frobnicate"},
		{"unknown option", []string{"--nope"}, ExitUsage, "", "flag provided but not defined"},
		{"extra argument", []string{"install", "--check", "x"}, ExitUsage, "", "unexpected argument: x"},
		{"exclusive", []string{"--check", "--uninstall"}, ExitUsage, "", "exclude each other"},
		{"relative home", []string{"--check", "--home", "rel"}, ExitUsage, "", "must be an absolute path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errb bytes.Buffer
			code := Run(context.Background(), tc.args, &out, &errb, "v-test")
			if code != tc.code {
				t.Fatalf("exit %d, want %d; stderr %s", code, tc.code, errb.String())
			}
			if !strings.Contains(out.String(), tc.stdout) || !strings.Contains(errb.String(), tc.stderr) {
				t.Fatalf("stdout %q stderr %q", out.String(), errb.String())
			}
		})
	}
}

func TestPublicSourceIgnoresCredentials(t *testing.T) {
	t.Setenv("GH_TOKEN", "unused")
	t.Setenv("CENTURION_INSTALLER_REPO", "")
	for _, install := range []bool{true, false} {
		src, err := source(context.Background(), options{install: install}, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		g, ok := src.(fetch.GitHub)
		if !ok || g.Installer != "locusipse/installer" || g.Token != "" {
			t.Fatal("expected anonymous public release source")
		}
	}
}
