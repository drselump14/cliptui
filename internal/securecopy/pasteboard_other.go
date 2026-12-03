//go:build !darwin

package securecopy

import "errors"

var errUnsupported = errors.New("secure-copy works on macOS only")

func trusted() bool                      { return true }
func changeCount() int                   { return 0 }
func clearPasteboard()                   {}
func sendCopy() error                    { return errUnsupported }
func conceal() (int, error)              { return 0, errUnsupported }
func writeConcealed([]byte) (int, error) { return 0, errUnsupported }
