package cmd

import (
	"github.com/Quentin-BRG/MailSplice/internal/config"
	"github.com/Quentin-BRG/MailSplice/pkg/driver"
)

var (
	loadConfigFunc    = config.Load
	driverFactoryFunc = driver.NewFromAccount
)
