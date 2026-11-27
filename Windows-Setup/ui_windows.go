package main

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

func appBrowser() string {
	for _, folder := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		root := os.Getenv(folder)
		if root == "" {
			continue
		}
		for _, path := range []string{
			filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(root, "Google", "Chrome", "Application", "chrome.exe"),
		} {
			if isFile(path) {
				return path
			}
		}
	}
	return ""
}

func startSetupWindow(url string) (<-chan error, func(), error) {
	if browser := appBrowser(); browser != "" {
		profile, err := os.MkdirTemp("", "ccursor-setup-ui-")
		if err != nil {
			return nil, nil, err
		}
		command := exec.Command(browser, "--app="+url, "--user-data-dir="+profile, "--window-size=1210,765", "--no-first-run", "--no-default-browser-check", "--disable-background-mode")
		if err := command.Start(); err != nil {
			os.RemoveAll(profile)
			return nil, nil, err
		}
		done := make(chan error, 1)
		go func() { done <- command.Wait() }()
		return done, func() {
			command.Process.Kill()
			os.RemoveAll(profile)
		}, nil
	}

	if err := openDefaultBrowser(url); err != nil {
		return nil, nil, fmt.Errorf("could not open a desktop browser for Cursor++ Setup: %w", err)
	}
	return nil, func() {}, nil
}

func openDefaultBrowser(url string) error {
	command := exec.Command(systemProgram("rundll32.exe"), "url.dll,FileProtocolHandler", url)
	if err := command.Start(); err != nil {
		return err
	}
	go command.Wait()
	return nil
}

func reportLaunchError(message string) {
	text, _ := syscall.UTF16PtrFromString(message)
	title, _ := syscall.UTF16PtrFromString("Cursor++ Setup")
	syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(
		0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0x10)
}

const setupUpdateCommand = `
$ErrorActionPreference = 'Stop'
$target = $env:CCURSOR_UPDATE_TARGET
$replacement = $env:CCURSOR_UPDATE_REPLACEMENT
$stage = [IO.Path]::GetDirectoryName($replacement)
$backup = [IO.Path]::Combine($stage, 'previous-setup.exe')
$keepBackup = $false
try {
    $parent = Get-Process -Id ([int]$env:CCURSOR_UPDATE_PARENT) -ErrorAction SilentlyContinue
    if ($parent -and -not $parent.WaitForExit(15000)) { throw 'The setup app did not exit. Open it again and retry the update.' }
    [IO.File]::Replace($replacement, $target, $backup)
    try { Start-Process -FilePath $target }
    catch {
        try { [IO.File]::Replace($backup, $target, $null) }
        catch { $keepBackup = $true; throw "The previous executable is at $backup" }
        throw 'Could not restart the app. The previous version was restored.'
    }
}
catch {
    if ([IO.File]::Exists($backup)) { $keepBackup = $true }
    Add-Type -AssemblyName System.Windows.Forms
    [Windows.Forms.MessageBox]::Show($_.Exception.Message, 'Cursor++ Setup') | Out-Null
}
finally {
    if (-not $keepBackup) { Remove-Item -LiteralPath $stage -Recurse -Force -ErrorAction SilentlyContinue }
}
`

func activateSetupUpdate(target, replacement string) (bool, error) {
	code := utf16.Encode([]rune(setupUpdateCommand))
	encoded := make([]byte, len(code)*2)
	for i, value := range code {
		binary.LittleEndian.PutUint16(encoded[i*2:], value)
	}
	program := systemProgram(filepath.Join("WindowsPowerShell", "v1.0", "powershell.exe"))
	command := exec.Command(program, "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-EncodedCommand", base64.StdEncoding.EncodeToString(encoded))
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	command.Env = setEnvironment(os.Environ(), map[string]string{
		"CCURSOR_UPDATE_TARGET": target, "CCURSOR_UPDATE_REPLACEMENT": replacement,
		"CCURSOR_UPDATE_PARENT": strconv.Itoa(os.Getpid()),
	})
	if err := command.Start(); err != nil {
		return false, fmt.Errorf("Could not start the Windows update helper: %w", err)
	}
	go command.Wait()
	return true, nil
}

func openCursor(target cursorInstall) error {
	command := exec.Command(target.program)
	command.Dir = filepath.Dir(target.program)
	command.Env = setEnvironment(os.Environ(), map[string]string{"ELECTRON_RUN_AS_NODE": ""})
	if err := command.Start(); err != nil {
		return err
	}
	go command.Wait()
	return nil
}
