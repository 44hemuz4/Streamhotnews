//go:build !windows

package main

import (
	"errors"
	"runtime"
)

func requestExit() {}
func createShortcut() (string, error) {
	return "", errors.New("Ярлык доступен только на Windows")
}
func launchInstaller(string, string, string) error {
	return errors.New("Установка доступна только на Windows")
}
func workingSetMB() float64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return float64(m.HeapAlloc) / (1024 * 1024)
}

func launchPreview(string) error {
	return errors.New("Beta доступна только на Windows")
}
