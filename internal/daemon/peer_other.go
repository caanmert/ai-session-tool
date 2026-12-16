//go:build !linux && !darwin

package daemon

import "errors"

// peerUID is not available here, so no connection is accepted.
func peerUID(int) (int, error) {
	return -1, errors.New("checking a connection's user is not supported on this system")
}
