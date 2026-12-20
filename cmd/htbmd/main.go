package main

import (
	"os"

	"github.com/purpesec/htbmd-cli/internal/cli"
)

// Injected by GoReleaser via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(cli.Run(os.Args[1:], version))
}
