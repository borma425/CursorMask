package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const nodeRelease = "v24.19.0"

func setupPrivateRoot() string {
	dir, err := setupDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "cursor", "usr", "share", "cursor")
}

func defaultCursorSelection() string {
	if os.Getenv("CCURSOR_CURSOR_ROOT") != "" {
		return ""
	}
	program, err := os.Executable()
	if err != nil {
		return ""
	}
	path := filepath.Join(filepath.Dir(filepath.Dir(program)), "Cursor")
	if candidate, ok := inspectCursor(path); ok && candidate.state == patched {
		return path
	}
	return ""
}

func inventoryPaths() []string {
	paths := []string{"/usr/share/cursor", "/usr/lib/cursor", "/opt/Cursor", "/opt/cursor", setupPrivateRoot(), defaultCursorSelection()}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".local", "share", "cursor"))
	}
	if command, err := exec.LookPath("cursor"); err == nil {
		if real, err := filepath.EvalSymlinks(command); err == nil {
			dir := filepath.Dir(real)
			if filepath.Base(dir) == "bin" {
				dir = filepath.Dir(dir)
			}
			paths = append(paths, dir)
		}
	}
	return paths
}

func execHidden(ctx context.Context, program string, env []string, directory string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, program, args...)
	command.Dir, command.Env = directory, env
	data, err := command.CombinedOutput()
	return plainOutput(string(data)), err
}

func npxScript(executable string) string {
	dir := filepath.Dir(executable)
	candidates := []string{
		filepath.Join(dir, "node_modules", "npm", "bin", "npx-cli.js"),
		filepath.Join(filepath.Dir(dir), "lib", "node_modules", "npm", "bin", "npx-cli.js"),
	}
	if path, err := exec.LookPath("npx"); err == nil {
		if real, err := filepath.EvalSymlinks(path); err == nil && strings.HasSuffix(real, ".js") {
			candidates = append(candidates, real)
		}
	}
	for _, path := range candidates {
		if exists(path) {
			return path
		}
	}
	return ""
}

func linuxArchives() (suffix, checksum string) {
	if runtime.GOARCH == "arm64" {
		return "arm64", "d28c8a5bf0a808f0ed434a1dce8c54ae98f0371c0bd86ac58abc613f73e6643f"
	}
	return "x64", "f625d97cd707df4ff96254916fbc5ff014f09c09effe5a1e0ca8f6d41a8789d4"
}

func linuxNodeDir() string {
	suffix, _ := linuxArchives()
	return "node-" + nodeRelease + "-linux-" + suffix
}

func findNode(ctx context.Context) nodeInstall {
	var candidates []string
	if path, err := exec.LookPath("node"); err == nil {
		if real, err := filepath.EvalSymlinks(path); err == nil {
			candidates = append(candidates, real)
		}
		candidates = append(candidates, path)
	}
	if dir, err := setupDir(); err == nil {
		candidates = append(candidates, filepath.Join(dir, "tools", linuxNodeDir(), "bin", "node"))
	}
	for _, path := range candidates {
		if node := nodeFrom(ctx, path); node.program != "" {
			return node
		}
	}
	return nodeInstall{}
}

func nodeSetup(ctx context.Context, dir string) (nodeInstall, error) {
	tar, err := exec.LookPath("tar")
	if err != nil {
		return nodeInstall{}, errors.New("Install tar to extract the official Node.js download.")
	}
	name := linuxNodeDir()
	_, checksum := linuxArchives()
	destination := filepath.Join(dir, "tools", name)
	if exists(destination) {
		return nodeInstall{}, errors.New("The private Node.js directory needs review.")
	}
	stage, err := os.MkdirTemp(dir, "node-")
	if err != nil {
		return nodeInstall{}, err
	}
	defer os.RemoveAll(stage)
	file := filepath.Join(stage, name+".tar.gz")
	source := "https://nodejs.org/download/release/" + nodeRelease + "/" + name + ".tar.gz"
	sum, err := download(ctx, source, file, map[string]bool{"nodejs.org": true}, 100<<20)
	if err != nil {
		return nodeInstall{}, err
	}
	if sum != checksum {
		return nodeInstall{}, errors.New("The Node.js archive did not match its SHA-256 checksum.")
	}
	if output, err := execHidden(ctx, tar, nil, stage, "--no-same-owner", "--no-same-permissions", "-xzf", file); err != nil {
		return nodeInstall{}, fmt.Errorf("could not extract the Node.js archive: %s", output)
	}
	if nodeFrom(ctx, filepath.Join(stage, name, "bin", "node")).program == "" {
		return nodeInstall{}, errors.New("The downloaded Node.js and npm could not start.")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
		return nodeInstall{}, err
	}
	if err := os.Rename(filepath.Join(stage, name), destination); err != nil {
		return nodeInstall{}, err
	}
	node := nodeFrom(ctx, filepath.Join(destination, "bin", "node"))
	if node.program == "" {
		return nodeInstall{}, errors.New("The private Node.js could not start after extraction.")
	}
	return node, nil
}

func cursorIsRunning(ctx context.Context) (bool, error) {
	entries, err := filepath.Glob("/proc/[0-9]*/exe")
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		path, err := os.Readlink(entry)
		if err == nil && filepath.Base(path) == "cursor" {
			return true, nil
		}
	}
	return false, nil
}

func cursorSetup(ctx context.Context, dir string) error {
	extractor, err := exec.LookPath("dpkg-deb")
	if err != nil {
		return errors.New("This Linux setup downloads Cursor's .deb package. Install Cursor from cursor.com/download and scan again on other distributions.")
	}
	destination := filepath.Join(dir, "cursor")
	if exists(destination) {
		return errors.New("The private Cursor directory contains a previous setup attempt.")
	}
	stage, err := os.MkdirTemp(dir, "cursor-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	suffix, _ := linuxArchives()
	source := "https://api2.cursor.sh/updates/download/golden/linux-" + suffix + "-deb/cursor/latest"
	file := filepath.Join(stage, "cursor.deb")
	if _, err := download(ctx, source, file, map[string]bool{"api2.cursor.sh": true, "downloads.cursor.com": true}, 700<<20); err != nil {
		return err
	}
	output := filepath.Join(stage, "package")
	if text, err := execHidden(ctx, extractor, nil, stage, "-x", file, output); err != nil {
		return fmt.Errorf("could not extract the official Cursor package: %s", text)
	}
	if _, ok := inspectCursor(filepath.Join(output, "usr", "share", "cursor")); !ok {
		return errors.New("The downloaded Cursor package did not contain the expected application files.")
	}
	return os.Rename(output, destination)
}

func openCursor(target cursorInstall) error {
	program := target.program
	var arguments []string
	if current := defaultCursorSelection(); current != "" && cursorAppRoot(current) == target.root {
		launcher := filepath.Join(filepath.Dir(current), "launch-cursor-plus-plus")
		if exists(launcher) {
			program = launcher
		}
	}
	if private := setupPrivateRoot(); private != "" && cursorAppRoot(private) == target.root {
		dir, err := setupDir()
		if err != nil {
			return err
		}
		arguments = append(arguments, "--disable-setuid-sandbox", "--user-data-dir", filepath.Join(dir, "cursor-profile"))
	}
	command := exec.Command(program, arguments...)
	command.Dir = filepath.Dir(target.program)
	command.Env = setEnvironment(os.Environ(), map[string]string{"ELECTRON_RUN_AS_NODE": ""})
	if err := command.Start(); err != nil {
		return err
	}
	go command.Wait()
	return nil
}
