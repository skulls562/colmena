//go:build !linux && !windows && !darwin

package isolate

func totalRAMMB() int { return 0 }

func freeRAMMB() int { return 0 }
