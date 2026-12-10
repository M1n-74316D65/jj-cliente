//go:build !darwin

package jjdl

import "context"

func clearQuarantine(context.Context, string) error {
	return nil
}
