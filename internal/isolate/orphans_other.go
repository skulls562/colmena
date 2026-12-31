//go:build !linux && !windows && !darwin

package isolate

func sweep(string, bool) error { return nil }
