package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSetupUpdateReplacesAndRestartsOnLinux(t *testing.T) {
	directory := t.TempDir()
	target := filepath.Join(directory, "setup")
	if err := os.WriteFile(target, []byte("previous build"), 0700); err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	replacement := filepath.Join(stage, "replacement")
	broken := []byte("#!/missing-test-interpreter\n")
	if err := os.WriteFile(replacement, broken, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := activateSetupUpdate(target, replacement); err == nil {
		t.Fatal("an unlaunchable update was accepted")
	}
	if current, err := os.ReadFile(target); err != nil || string(current) != "previous build" {
		t.Fatal("the previous build was not restored")
	}
	newBuild := []byte("#!/bin/sh\nprintf restarted > \"$0.started\"\n")
	if err := os.WriteFile(replacement, newBuild, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := activateSetupUpdate(target, replacement); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if marker, err := os.ReadFile(target + ".started"); err == nil && string(marker) == "restarted" {
			return
		}
	}
	t.Fatal("the updated executable did not restart")
}
