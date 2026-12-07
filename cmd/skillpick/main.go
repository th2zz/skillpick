// Command skillpick routes Agent Skills with hybrid BM25F retrieval, repository context, and progressive MCP/hook delivery.
package main

import (
	"context"
	"os"

	"github.com/th2zz/skillpick/internal/cli"
)

func main() {
	os.Exit(cli.Run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
