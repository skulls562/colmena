//go:build !linux && !windows && !darwin

package isolate

func totalRAMMB() int { return 0 }
