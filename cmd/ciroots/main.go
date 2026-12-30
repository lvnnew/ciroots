package main

import (
	"github.com/lvnnew/ciroots/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		cli.ExitWithError(err)
	}
}
