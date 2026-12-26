//go:build !windows && !darwin

package stream

import "context"

func confirmPairing(context.Context, string, string) bool { return false }
