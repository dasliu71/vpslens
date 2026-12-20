//go:build !linux

package main

import (
	"context"
	"database/sql"
	"errors"
)

var errV65LinuxRequired = errors.New("full health runner requires Linux; ordinary monitoring is unaffected")

func v65MakeOptionalPanel(context.Context, *sql.DB, string) (*v65Panel, error) {
	return nil, errV65LinuxRequired
}
func v65ValidateLocalConfig(context.Context, string) error { return errV65LinuxRequired }
