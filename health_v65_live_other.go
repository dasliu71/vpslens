//go:build !linux

package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
)

var errV65LinuxRequired = errors.New("full health runner requires Linux; ordinary monitoring is unaffected")

func v65MakeOptionalPanel(_ context.Context, _ *sql.DB, path string) (*v65Panel, error) {
	if path == "" {
		return nil, nil
	}
	return nil, errV65LinuxRequired
}
func v65ValidateLocalConfig(context.Context, string, bool) error { return errV65LinuxRequired }
func v65RetryInternational(context.Context, string, string, string, io.Writer) error {
	return errV65LinuxRequired
}
