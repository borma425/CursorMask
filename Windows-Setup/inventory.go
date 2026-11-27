package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const packageVersion = "@cometix/ccursor@0.0.17"

type installState uint8

const (
	clean installState = iota
	patched
	partial
)

type cursorInstall struct {
	root, program, version, extension string
	state                             installState
}

type nodeInstall struct {
	program, npx, version string
}

type inventory struct {
	cursors []cursorInstall
	node    nodeInstall
}

type manifest struct {
	Name, Publisher, Version, Main string
}

func readManifest(path string) manifest {
	data, err := os.ReadFile(path)
	if err != nil {
		return manifest{}
	}
	var value manifest
	if json.Unmarshal(data, &value) != nil {
		return manifest{}
	}
	return value
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func containsText(path, marker string) bool {
	data, err := os.ReadFile(path)
	return err == nil && strings.Contains(string(data), marker)
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func cursorAppRoot(path string) string {
	path = filepath.Clean(strings.Trim(strings.TrimSpace(path), "\""))
	if strings.EqualFold(filepath.Base(path), "cursor.exe") || (filepath.Base(path) == "cursor" && isFile(path)) {
		path = filepath.Dir(path)
	}
	if strings.EqualFold(filepath.Base(path), "app") && strings.EqualFold(filepath.Base(filepath.Dir(path)), "resources") {
		return path
	}
	return filepath.Join(path, "resources", "app")
}

func inspectCursor(path string) (cursorInstall, bool) {
	root := cursorAppRoot(path)
	workbench := filepath.Join(root, "out", "vs", "workbench")
	desktop := filepath.Join(workbench, "workbench.desktop.main.js")
	base := filepath.Dir(filepath.Dir(root))
	program := filepath.Join(base, "Cursor.exe")
	if !isFile(program) {
		program = filepath.Join(base, "cursor")
	}
	version := readManifest(filepath.Join(root, "package.json")).Version
	if version == "" || !isFile(program) || !exists(filepath.Join(root, "product.json")) || !exists(desktop) {
		return cursorInstall{}, false
	}

	extensionDir := filepath.Join(root, "extensions", "cursor2plus")
	ext := readManifest(filepath.Join(extensionDir, "package.json"))
	result := cursorInstall{root: root, program: program, version: version, extension: ext.Version}
	glass := filepath.Join(workbench, "workbench.glass.main.js")
	desktopReady := containsText(desktop, "CURSOR-BYOK-HOOK-START")
	glassReady := !exists(glass) || containsText(glass, "CURSOR-BYOK-HOOK-START")
	backups, _ := filepath.Glob(filepath.Join(root, "product.json.backup-byok-*"))
	switch {
	case ext.Name == "cursor2plus" && ext.Publisher == "cometix-space" && ext.Version != "" &&
		ext.Main != "" && exists(filepath.Join(extensionDir, ext.Main)) && desktopReady && glassReady:
		result.state = patched
	case exists(extensionDir) || desktopReady || len(backups) != 0:
		result.state = partial
	}
	return result, true
}

func collectCursors(paths []string) []cursorInstall {
	seen := make(map[string]bool)
	var found []cursorInstall
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		canonical := cursorAppRoot(path)
		if real, err := filepath.EvalSymlinks(canonical); err == nil {
			canonical = real
		}
		key := strings.ToLower(canonical)
		if !seen[key] {
			seen[key] = true
			if install, ok := inspectCursor(canonical); ok {
				found = append(found, install)
			}
		}
	}
	return found
}

func canInstall(state inventory) bool {
	return len(state.cursors) == 0 || (len(state.cursors) == 1 && state.cursors[0].state == clean)
}

var ansiEscape = regexp.MustCompile("\x1b\\[[0-9;]*[A-Za-z]")

func plainOutput(output string) string {
	return strings.TrimSpace(ansiEscape.ReplaceAllString(output, ""))
}

func compatible(output string) bool {
	output = plainOutput(output)
	return strings.Contains(output, "All patch targets matchable") &&
		!strings.Contains(output, "Some targets not matchable")
}

func verifiedStatus(output string) bool {
	text := plainOutput(output)
	return strings.Contains(text, "Extension installed") &&
		strings.Contains(text, "Renderer hook injected (desktop)") &&
		!strings.Contains(text, "✗")
}
