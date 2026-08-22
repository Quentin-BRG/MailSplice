package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/Quentin-BRG/MailSplice/cmd"
)

func main() {
	if err := cmd.NewRootCmd().Execute(); err != nil {
		if errors.Is(err, cmd.ErrSendFailureForExit()) || errors.Is(err, cmd.ErrPolicyDecisionForExit()) {
			os.Exit(1)
		}
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
