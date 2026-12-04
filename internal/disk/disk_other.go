//go:build !unix

package disk

import "errors"

// Usage is not implemented on this platform; PiDrop's server targets Linux.
func Usage(string) (free, total uint64, err error) {
	return 0, 0, errors.New("disk usage is not supported on this platform")
}
