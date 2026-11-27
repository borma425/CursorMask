package main

import (
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed webview_linux.py
var linuxWebView string

func startSetupWindow(url string) (<-chan error, func(), error) {
	python := "/usr/bin/python3"
	if !isFile(python) {
		return nil, nil, fmt.Errorf("Cursor++ Setup requires the system Python 3, GTK 4, and WebKitGTK 6.0")
	}
	command := exec.Command(python, "-I", "-c", linuxWebView)
	command.Stdin = strings.NewReader(url + "\n")
	command.Stderr = os.Stderr
	if err := command.Start(); err != nil {
		return nil, nil, err
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	return done, func() { command.Process.Signal(os.Interrupt) }, nil
}

func reportLaunchError(message string) { fmt.Fprintln(os.Stderr, message) }

func openDefaultBrowser(url string) error {
	if isFile("/usr/bin/gio") {
		return exec.Command("/usr/bin/gio", "open", url).Run()
	}
	command := exec.Command("/usr/bin/xdg-open", url)
	if err := command.Start(); err != nil {
		return err
	}
	go command.Wait()
	return nil
}

func activateSetupUpdate(target, replacement string) (bool, error) {
	if err := os.Chmod(replacement, 0755); err != nil {
		return false, fmt.Errorf("Could not make the update executable: %w", err)
	}
	backup := filepath.Join(filepath.Dir(replacement), "previous-setup")
	if err := os.Link(target, backup); err != nil {
		return false, fmt.Errorf("Could not back up the current setup app: %w", err)
	}
	if err := os.Rename(replacement, target); err != nil {
		return false, fmt.Errorf("Could not replace the current setup app: %w", err)
	}
	command := exec.Command(target)
	if err := command.Start(); err != nil {
		if restoreErr := os.Rename(backup, target); restoreErr != nil {
			return true, fmt.Errorf("Could not restart the app. The previous executable is at %s", backup)
		}
		return false, fmt.Errorf("Could not restart the app. The previous version was restored: %w", err)
	}
	go command.Wait()
	return false, nil
}
