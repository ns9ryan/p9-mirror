package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"oa.98ent.com/p9/member-wallet-loadtest/internal/command"
)

func main() {
	if err := command.Run(context.Background(), os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}

		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
