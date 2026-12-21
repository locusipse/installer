// Command centurion-update installs, updates and uninstalls Centurion and
// Centurion Explorer in ~/.centurion. The installer's spec, in products,
// describes its options, the layout and both manifests.
package main

import (
	"context"
	"os"
	"path/filepath"

	"github.com/locusipse/installer/internal/cli"
	"github.com/locusipse/installer/internal/ctrn"
)

// version is set at release time with -ldflags "-X main.version=<release>".
var version = "dev"

func main() {
	if filepath.Base(os.Args[0]) == "ctrn" {
		ctrn.Main(version)
		return
	}
	os.Exit(cli.Run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, version))
}
