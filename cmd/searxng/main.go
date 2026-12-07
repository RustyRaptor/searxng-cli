// Command searxng searches SearXNG and extracts readable web pages as JSON.
package main

import (
	"os"

	"github.com/RustyRaptor/searxng-cli/internal/cli"
)

// version is set at build time: -ldflags "-X main.version=<version>".
var version = "dev"

func main() {
	cli.Version = version
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
