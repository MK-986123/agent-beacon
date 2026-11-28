//go:build windows

package asymptoteobserve

import (
	"errors"
	"github.com/asymptote-labs/agent-beacon/pkg/asymptoteobserve/privatefs"
	"os"
)

func openJSONLSinkFile(path string) (*os.File, error) {
	f, err := privatefs.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, false)
	if errors.Is(err, privatefs.ErrNotPrivate) {
		return nil, errors.Join(ErrSinkFileNotPrivate, err)
	}
	return f, err
}
