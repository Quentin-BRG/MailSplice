package cmd

import (
	"fmt"

	"github.com/Quentin-BRG/MailSplice/internal/config"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
)

func resolveMessageTarget(configPath, cliAccount, value string) (config.AccountConfig, string, error) {
	qualifiedAccount, rawID, qualified, err := schema.ParseQualifiedID(value)
	if err != nil {
		return config.AccountConfig{}, "", err
	}
	if qualified {
		if cliAccount != "" && cliAccount != qualifiedAccount {
			return config.AccountConfig{}, "", fmt.Errorf("qualified id belongs to account %s, not %s", qualifiedAccount, cliAccount)
		}
		cliAccount, value = qualifiedAccount, rawID
	}
	account, err := resolveSelectedAccount(configPath, cliAccount, "")
	return account, value, err
}
