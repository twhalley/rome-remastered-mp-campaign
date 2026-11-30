//go:build !windows && !linux

package overlay

import (
	"context"
	"errors"
)

func run(context.Context, Source) error {
	return errors.New("the on-screen label is not available on this system; use the status page")
}
