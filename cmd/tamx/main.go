// Command tamx is the tamx CLI and stdio MCP server.
package main

import (
	"os"

	"github.com/shidoh/tamx/internal/cli"
)

var version = "dev"

func main() {
	cli.Version = version
	os.Exit(cli.Execute())
}
