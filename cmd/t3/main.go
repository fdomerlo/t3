package main

import (
	"context"
	"fmt"
	"os"

	"github.com/fdomerlo/tui-task-traker/internal/cli"
)

func main() {
	rootCmd := cli.NewRootCmd(cli.Options{})
	if err := rootCmd.ExecuteContext(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
