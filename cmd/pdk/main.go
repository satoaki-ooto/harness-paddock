package main

import (
	"os"

	"paddock/internal/cli"
)

func main() {
	os.Exit(cli.Run("pdk", os.Args[1:], os.Stdout, os.Stderr))
}
