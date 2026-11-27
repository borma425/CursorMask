package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func setupDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "CCursorSetup"), nil
}

func scan(ctx context.Context, override string) (inventory, error) {
	paths := inventoryPaths()
	if override != "" {
		paths = []string{override}
	} else if configured := strings.TrimSpace(os.Getenv("CCURSOR_CURSOR_ROOT")); configured != "" {
		paths = []string{configured}
		override = configured
	}
	cursors := collectCursors(paths)
	if override != "" && len(cursors) == 0 {
		return inventory{}, errors.New("The selected folder does not contain a Cursor installation. Enter the folder containing Cursor.exe.")
	}
	return inventory{cursors: cursors, node: findNode(ctx)}, nil
}

var nodeVersion = regexp.MustCompile("^v([0-9]+)\\.[0-9]+\\.[0-9]+")

func nodeFrom(ctx context.Context, executable string) nodeInstall {
	if !exists(executable) {
		return nodeInstall{}
	}
	npx := npxScript(executable)
	if npx == "" {
		return nodeInstall{}
	}
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	version, err := execHidden(probe, executable, nil, filepath.Dir(executable), "--version")
	match := nodeVersion.FindStringSubmatch(version)
	if err != nil || match == nil {
		return nodeInstall{}
	}
	major, _ := strconv.Atoi(match[1])
	if major < 18 {
		return nodeInstall{}
	}
	if _, err = execHidden(probe, executable, nil, filepath.Dir(executable), npx, "--version"); err != nil {
		return nodeInstall{}
	}
	return nodeInstall{program: executable, npx: npx, version: version}
}

func setEnvironment(original []string, variables map[string]string) []string {
	var output []string
	for _, entry := range original {
		key, _, _ := strings.Cut(entry, "=")
		if _, replaced := variables[strings.ToUpper(key)]; !replaced {
			output = append(output, entry)
		}
	}
	for key, value := range variables {
		if value != "" {
			output = append(output, key+"="+value)
		}
	}
	return output
}

func ccursorCommand(ctx context.Context, node nodeInstall, cursor cursorInstall, dir, action string) (string, error) {
	vars := map[string]string{
		"PATH":                      filepath.Dir(node.program) + string(os.PathListSeparator) + os.Getenv("PATH"),
		"CCURSOR_CURSOR_ROOT":       cursor.root,
		"NPM_CONFIG_REGISTRY":       "https://registry.npmjs.org/",
		"NPM_CONFIG_IGNORE_SCRIPTS": "true",
		"NPM_CONFIG_NOTIFY":         "false",
		"NO_COLOR":                  "1",
	}
	if action != "install" {
		probe, cancel := context.WithTimeout(ctx, 4*time.Minute)
		defer cancel()
		ctx = probe
	}
	return execHidden(ctx, node.program, setEnvironment(os.Environ(), vars), dir, node.npx, "--yes", packageVersion, action)
}

func canPatch(ctx context.Context, cursor cursorInstall) error {
	running, err := cursorIsRunning(ctx)
	if err != nil {
		return err
	}
	if running {
		return errors.New("Save your work and close all Cursor windows, then choose Check again.")
	}
	for _, name := range []string{"product.json", filepath.Join("out", "vs", "workbench", "workbench.desktop.main.js")} {
		file, err := os.OpenFile(filepath.Join(cursor.root, name), os.O_WRONLY, 0)
		if err != nil {
			return errors.New("The selected Cursor files are read-only for this account. Select a writable user installation.")
		}
		if err := file.Close(); err != nil {
			return err
		}
	}
	return nil
}

func install(ctx context.Context, override string, progress func(string)) error {
	state, err := scan(ctx, override)
	if err != nil {
		return err
	}
	if !canInstall(state) {
		return errors.New("The Cursor inventory changed. Review the selected installation before applying changes.")
	}
	dir, err := setupDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lockPath := filepath.Join(dir, "install.lock")
	lock, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("could not take the setup lock: %w", err)
	}
	defer func() { lock.Close(); os.Remove(lockPath) }()
	running, err := cursorIsRunning(ctx)
	if err != nil {
		return err
	}
	if running {
		return errors.New("Save your work and close all Cursor windows, then choose Check again.")
	}
	if len(state.cursors) == 0 {
		progress("Downloading the official Cursor desktop package.")
		if err := cursorSetup(ctx, dir); err != nil {
			return err
		}
		state, err = scan(ctx, override)
		if err != nil {
			return err
		}
	}
	if len(state.cursors) != 1 || state.cursors[0].state != clean {
		return errors.New("A single unpatched Cursor installation could not be verified. Check the installed paths.")
	}
	target := state.cursors[0]
	if err := canPatch(ctx, target); err != nil {
		return err
	}
	node := state.node
	if node.program == "" {
		progress("Downloading a private copy of Node.js and npm for this setup tool.")
		node, err = nodeSetup(ctx, dir)
		if err != nil {
			return err
		}
	} else {
		progress("Reusing Node.js " + node.version + ".")
	}
	progress("Checking Cursor " + target.version + " before applying patches.")
	output, err := ccursorCommand(ctx, node, target, dir, "check")
	progress(output)
	if err != nil || !compatible(output) {
		return errors.New("This Cursor build did not pass the installer compatibility check. See the results above.")
	}
	again, ok := inspectCursor(target.root)
	if !ok || again.version != target.version || again.state != clean {
		return errors.New("The selected Cursor files changed during the compatibility check. Run the check again.")
	}
	if err := canPatch(ctx, again); err != nil {
		return err
	}
	progress("Installing Cursor++ and preserving the installer backups.")
	output, err = ccursorCommand(ctx, node, target, dir, "install")
	progress(output)
	if err != nil || !strings.Contains(output, "Installation complete!") {
		return errors.New("The installer did not confirm completion. Check the details before retrying.")
	}
	progress("Verifying installed files.")
	output, err = ccursorCommand(ctx, node, target, dir, "status")
	progress(output)
	if err != nil || !verifiedStatus(output) {
		return errors.New("The status check found an incomplete installation. See the details before retrying.")
	}
	return nil
}

func localServiceReady(ctx context.Context) bool {
	probe, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probe, http.MethodGet, "http://127.0.0.1:39831/health", nil)
	if err != nil {
		return false
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	var health struct {
		OK   bool
		Mode string
	}
	return response.StatusCode == http.StatusOK &&
		json.NewDecoder(io.LimitReader(response.Body, 2048)).Decode(&health) == nil && health.OK && health.Mode == "byok"
}
