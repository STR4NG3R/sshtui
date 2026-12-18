package main

import (
	"runtime"
	"strconv"
)

func itoa(i int) string { return strconv.Itoa(i) }
func isWindows() bool   { return runtime.GOOS == "windows" }
func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
