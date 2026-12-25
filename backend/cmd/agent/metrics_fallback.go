//go:build !linux && !windows

package main

func getSystemMetrics() systemMetrics { return systemMetrics{} }
