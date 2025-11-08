package main

import (
	"os"

	"github.com/swiss-software-tool/bpm/internal/cli"
)

func main() {
	if err := cli.NewRootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}
