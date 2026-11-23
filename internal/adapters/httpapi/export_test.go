package httpapi

import "time"

// SetUploadIdleTimeoutForTest shortens the upload stall timeout and returns
// a func that restores it.
func SetUploadIdleTimeoutForTest(d time.Duration) (restore func()) {
	prev := uploadIdleTimeout
	uploadIdleTimeout = d
	return func() { uploadIdleTimeout = prev }
}
