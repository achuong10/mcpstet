//go:build !windows

package files

func busy(error) bool { return false }
