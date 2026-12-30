//go:build !linux

package voicepermitreview

import "context"
func ReadInstalledDirectHostReceipt(context.Context)(Signed,error){return Signed{},ErrReviewTransport}
