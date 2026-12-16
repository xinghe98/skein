//go:build !windows && !darwin && !linux

package acp

import "context"

// readDroidKeyringKey reports OS keyring unavailability on unsupported platforms.
func readDroidKeyringKey(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, errDroidKeyringUnavailable
}
