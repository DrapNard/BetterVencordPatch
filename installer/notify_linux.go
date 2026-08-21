//go:build linux
// +build linux

package main

import "os/exec"

func notify(title, message string) error {
	return exec.Command("notify-send", title, message).Run()
}
