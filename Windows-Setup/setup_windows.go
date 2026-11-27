package main

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const nodeRelease = "v24.19.0"

type platformDownloads struct {
	nodeSuffix, nodeSHA, cursorSuffix string
}

func downloadsFor(arch string) (platformDownloads, error) {
	switch arch {
	case "amd64":
		return platformDownloads{"x64", "57f71ab3652e797d84acddc79c81cc9ff1c6ddb2a1974cdb83f00fee9bff4c73", "x64"}, nil
	case "arm64":
		return platformDownloads{"arm64", "8502f4a50b458d4cc38ed8f2001556c2cd239d464920f74017926ccb1e1c157f", "arm64"}, nil
	default:
		return platformDownloads{}, errors.New("This Windows architecture is not supported.")
	}
}

func execHidden(ctx context.Context, program string, env []string, directory string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, program, args...)
	command.Dir = directory
	command.Env = env
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	data, err := command.CombinedOutput()
	return plainOutput(string(data)), err
}

func inventoryPaths() []string {
	var paths []string
	if app := os.Getenv("LOCALAPPDATA"); app != "" {
		paths = append(paths, filepath.Join(app, "Programs", "Cursor"))
	}
	for _, variable := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)"} {
		if directory := os.Getenv(variable); directory != "" {
			paths = append(paths, filepath.Join(directory, "Cursor"))
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, "scoop", "apps", "cursor", "current"))
	}
	if command, err := exec.LookPath("cursor"); err == nil {
		directory := filepath.Dir(command)
		if strings.EqualFold(filepath.Base(directory), "bin") {
			directory = filepath.Dir(directory)
		}
		paths = append(paths, directory)
	}
	return paths
}

func nodeArchiveDirectory(platform platformDownloads) string {
	return "node-" + nodeRelease + "-win-" + platform.nodeSuffix
}

func findNode(ctx context.Context) nodeInstall {
	var candidates []string
	if executable, err := exec.LookPath("node.exe"); err == nil {
		candidates = append(candidates, executable)
	}
	for _, variable := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)"} {
		if directory := os.Getenv(variable); directory != "" {
			candidates = append(candidates, filepath.Join(directory, "nodejs", "node.exe"))
		}
	}
	if user, err := os.UserCacheDir(); err == nil {
		candidates = append(candidates, filepath.Join(user, "Programs", "nodejs", "node.exe"))
	}
	if dir, err := setupDir(); err == nil {
		if platform, err := downloadsFor(runtime.GOARCH); err == nil {
			candidates = append(candidates, filepath.Join(dir, "tools", nodeArchiveDirectory(platform), "node.exe"))
		}
	}
	for _, executable := range candidates {
		if node := nodeFrom(ctx, executable); node.program != "" {
			return node
		}
	}
	return nodeInstall{}
}

func nodeSetup(ctx context.Context, dir string) (nodeInstall, error) {
	platform, err := downloadsFor(runtime.GOARCH)
	if err != nil {
		return nodeInstall{}, err
	}
	name := nodeArchiveDirectory(platform)
	tools := filepath.Join(dir, "tools")
	destination := filepath.Join(tools, name)
	if exists(destination) {
		return nodeInstall{}, errors.New("The setup tool's private Node.js folder is incomplete. Move that folder aside and check again.")
	}
	stage, err := os.MkdirTemp(dir, "node-")
	if err != nil {
		return nodeInstall{}, err
	}
	defer os.RemoveAll(stage)
	archive := filepath.Join(stage, name+".zip")
	url := fmt.Sprintf("https://nodejs.org/download/release/%s/%s.zip", nodeRelease, name)
	sum, err := download(ctx, url, archive, map[string]bool{"nodejs.org": true}, 100<<20)
	if err != nil {
		return nodeInstall{}, err
	}
	if sum != platform.nodeSHA {
		return nodeInstall{}, errors.New("The Node.js archive did not match the publisher's SHA-256 checksum.")
	}
	if err := extractNodeArchive(archive, stage); err != nil {
		return nodeInstall{}, err
	}
	if node := nodeFrom(ctx, filepath.Join(stage, name, "node.exe")); node.program == "" {
		return nodeInstall{}, errors.New("The downloaded Node.js and npm could not start.")
	}
	if err := os.MkdirAll(tools, 0700); err != nil {
		return nodeInstall{}, err
	}
	if err := os.Rename(filepath.Join(stage, name), destination); err != nil {
		return nodeInstall{}, err
	}
	node := nodeFrom(ctx, filepath.Join(destination, "node.exe"))
	if node.program == "" {
		return nodeInstall{}, errors.New("The private Node.js and npm failed their startup check.")
	}
	return node, nil
}

func systemProgram(path string) string {
	return filepath.Join(os.Getenv("SystemRoot"), "System32", path)
}

func cursorIsRunning(ctx context.Context) (bool, error) {
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := execHidden(probe, systemProgram("tasklist.exe"), nil, "", "/FI", "IMAGENAME eq Cursor.exe", "/FO", "CSV", "/NH")
	if err != nil {
		return false, fmt.Errorf("could not check whether Cursor is open: %w", err)
	}
	reader := csv.NewReader(strings.NewReader(output))
	reader.FieldsPerRecord = -1
	for {
		record, err := reader.Read()
		if err != nil {
			break
		}
		if len(record) > 0 && strings.EqualFold(record[0], "cursor.exe") {
			return true, nil
		}
	}
	return false, nil
}

func cursorSetup(ctx context.Context, dir string) error {
	platform, err := downloadsFor(runtime.GOARCH)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, "cursor-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	target := filepath.Join(stage, "CursorUserSetup.exe")
	url := "https://api2.cursor.sh/updates/download/golden/win32-" + platform.cursorSuffix + "-user/cursor/latest"
	if _, err := download(ctx, url, target, map[string]bool{"api2.cursor.sh": true, "downloads.cursor.com": true}, 700<<20); err != nil {
		return err
	}
	powershell := systemProgram(filepath.Join("WindowsPowerShell", "v1.0", "powershell.exe"))
	escaped := strings.ReplaceAll(target, "'", "''")
	instruction := "$s = Get-AuthenticodeSignature -LiteralPath '" + escaped + "'; " +
		"if ($s.Status -ne 'Valid' -or $s.SignerCertificate.Subject -notmatch '(?i)\\bAnysphere\\b') { Write-Output $s.Status; exit 3 }; Write-Output 'Publisher signature verified'"
	if output, err := execHidden(ctx, powershell, nil, stage, "-NoProfile", "-NonInteractive", "-Command", instruction); err != nil || output != "Publisher signature verified" {
		return errors.New("Windows could not verify the downloaded Cursor installer as signed by Anysphere.")
	}
	process := exec.Command(target, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/MERGETASKS=!runcursor")
	process.Dir = stage
	if output, err := process.CombinedOutput(); err != nil {
		return fmt.Errorf("Cursor's Windows installer failed: %w %s", err, plainOutput(string(output)))
	}
	return nil
}

func npxScript(executable string) string {
	path := filepath.Join(filepath.Dir(executable), "node_modules", "npm", "bin", "npx-cli.js")
	if exists(path) {
		return path
	}
	return ""
}

func defaultCursorSelection() string { return "" }
