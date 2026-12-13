//go:build !windows

package hitraceconv

func prepareManagedOutputGuard(*privateConversionDirPlatformState) error { return nil }
