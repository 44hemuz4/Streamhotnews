//go:build !windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

func devices() []Device { return []Device{{-1, "Windows only"}} }
func capture(context.Context, int, int, chan<- []int16, chan []int16) error {
	return errors.New("Микрофон доступен в Windows-сборке")
}
func configureCommand(*exec.Cmd) {}
func showError(s string)         { fmt.Fprintln(os.Stderr, s) }
func platformUI(a *App) {
	fmt.Println(baseURL)
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	<-c
}
