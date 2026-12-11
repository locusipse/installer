// Command centurion-update installs, updates and uninstalls Centurion and
// Centurion Explorer in ~/.centurion. The installer's spec, in products,
// describes its options, the layout and both manifests.
package main

import (
	"context"
	"os"

	"github.com/locusipse/installer/internal/cli"
)

// version is set at release time with -ldflags "-X main.version=<release>".
var version = "dev"

func main() {
	os.Exit(cli.Run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, version))
}
