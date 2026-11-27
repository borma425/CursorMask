package main

import (
	"context"
	"debug/elf"
	"debug/pe"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var setupVersion = "1.1.3"
var updateRepository string

const maxSetupDownload = 100 << 20

var releaseRepositoryPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
var releaseVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
var releaseDigestPattern = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

type setupReleaseAsset struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

type setupRelease struct {
	Tag        string              `json:"tag_name"`
	Draft      bool                `json:"draft"`
	Prerelease bool                `json:"prerelease"`
	Assets     []setupReleaseAsset `json:"assets"`
}

type setupUpdate struct {
	Current    string `json:"current"`
	Latest     string `json:"latest,omitempty"`
	Available  bool   `json:"available"`
	Configured bool   `json:"configured"`
	url        string
	asset      setupReleaseAsset
}

func versionParts(value string) ([3]int, bool) {
	parts := releaseVersionPattern.FindStringSubmatch(value)
	var version [3]int
	if parts == nil {
		return version, false
	}
	for i := range version {
		version[i], _ = strconv.Atoi(parts[i+1])
	}
	return version, true
}

func (release setupRelease) updateFor(current, repository, name string) (setupUpdate, error) {
	update := setupUpdate{Current: current, Configured: true}
	latest := strings.TrimPrefix(release.Tag, "v")
	from, validFrom := versionParts(current)
	to, validTo := versionParts(latest)
	if release.Draft || release.Prerelease || !validFrom || !validTo || release.Tag != "v"+latest {
		return update, errors.New("The release has an invalid version. Check again after a stable release is published.")
	}
	for i := range from {
		if to[i] != from[i] {
			update.Available = to[i] > from[i]
			break
		}
	}
	update.Latest = latest
	if !update.Available {
		return update, nil
	}
	for _, asset := range release.Assets {
		if asset.Name != name || asset.State != "uploaded" || !releaseDigestPattern.MatchString(asset.Digest) ||
			asset.Size <= 0 || asset.Size > maxSetupDownload {
			continue
		}
		update.asset = asset
		update.url = "https://github.com/" + repository + "/releases/download/" + release.Tag + "/" + name
		return update, nil
	}
	return update, errors.New("This release has no verified download for your system. Try again after the correct build is published.")
}

func setupAssetName(system, arch string) string {
	switch {
	case system == "linux" && arch == "amd64":
		return "CCursor-Setup-Linux-x64"
	case system == "windows" && arch == "amd64":
		return "CCursor-Setup-x64.exe"
	case system == "windows" && arch == "arm64":
		return "CCursor-Setup-arm64.exe"
	}
	return ""
}

func checkSetupUpdate(ctx context.Context, client *http.Client, repository, version, name string) (setupUpdate, error) {
	update := setupUpdate{Current: version}
	if repository == "" {
		return update, nil
	}
	if !releaseRepositoryPattern.MatchString(repository) || name == "" {
		return update, errors.New("This build has an invalid update channel or an unsupported platform.")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+repository+"/releases/latest", nil)
	if err != nil {
		return update, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return update, errors.New("Could not reach GitHub. Check your connection and try again.")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return update, errors.New("This update channel has no public release yet.")
	case http.StatusForbidden, http.StatusTooManyRequests:
		return update, errors.New("GitHub limited update checks. Try again later.")
	case http.StatusOK:
	default:
		return update, fmt.Errorf("GitHub could not check for updates (HTTP %d). Try again later.", resp.StatusCode)
	}
	var release setupRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		return update, errors.New("Could not read the release information. Try again later.")
	}
	return release.updateFor(version, repository, name)
}

func currentSetupUpdate(ctx context.Context) (setupUpdate, error) {
	client := &http.Client{
		Timeout:       12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return checkSetupUpdate(ctx, client, updateRepository, setupVersion, setupAssetName(runtime.GOOS, runtime.GOARCH))
}

func verifySetupDownload(path, digest string, asset setupReleaseAsset, system, arch string) error {
	info, err := os.Stat(path)
	if err != nil || info.Size() != asset.Size || "sha256:"+digest != asset.Digest {
		return errors.New("The download failed its integrity check. Check for updates again.")
	}
	if system == "linux" {
		executable, err := elf.Open(path)
		if err == nil {
			defer executable.Close()
			if arch == "amd64" && executable.Machine == elf.EM_X86_64 && executable.Class == elf.ELFCLASS64 &&
				(executable.Type == elf.ET_EXEC || executable.Type == elf.ET_DYN) {
				return nil
			}
		}
	}
	if system == "windows" {
		executable, err := pe.Open(path)
		if err == nil {
			defer executable.Close()
			if _, ok := executable.OptionalHeader.(*pe.OptionalHeader64); ok &&
				((arch == "amd64" && executable.Machine == pe.IMAGE_FILE_MACHINE_AMD64) ||
					(arch == "arm64" && executable.Machine == pe.IMAGE_FILE_MACHINE_ARM64)) {
				return nil
			}
		}
	}
	return errors.New("The downloaded file does not match this system. Check again after the correct build is published.")
}

func installSetupUpdate(ctx context.Context, update setupUpdate) error {
	original, err := os.Executable()
	if err != nil {
		return errors.New("Could not locate the running setup app.")
	}
	target, err := filepath.EvalSymlinks(original)
	if err != nil {
		return errors.New("Could not locate the setup app file.")
	}
	previous, err := os.Stat(target)
	if err != nil || !previous.Mode().IsRegular() {
		return errors.New("Could not read the setup app file.")
	}
	stage, err := os.MkdirTemp(filepath.Dir(target), ".ccursor-update-")
	if err != nil {
		return errors.New("Move Cursor++ Setup to a folder you can write to, then try again.")
	}
	keepStage := false
	defer func() {
		if !keepStage {
			os.RemoveAll(stage)
		}
	}()
	replacement := filepath.Join(stage, update.asset.Name)
	hosts := map[string]bool{"github.com": true, "release-assets.githubusercontent.com": true, "objects.githubusercontent.com": true}
	digest, err := download(ctx, update.url, replacement, hosts, update.asset.Size)
	if err != nil {
		return errors.New("Could not download the update. Check your connection or disk space, then try again.")
	}
	if err := verifySetupDownload(replacement, digest, update.asset, runtime.GOOS, runtime.GOARCH); err != nil {
		return err
	}
	current, err := os.Stat(target)
	if err != nil || !os.SameFile(previous, current) {
		return errors.New("The setup app changed during the download. Reopen it and check for updates again.")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	keepStage, err = activateSetupUpdate(target, replacement)
	return err
}

func serveSetupUpdate(session *setupSession, origin, path string, w http.ResponseWriter, r *http.Request) {
	if path == "api/update" && r.Method == http.MethodGet {
		update, err := currentSetupUpdate(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(update)
		return
	}
	if path != "api/update/install" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost || r.Header.Get("Origin") != origin || r.Header.Get("X-Setup-Request") != "1" {
		http.Error(w, "Local setup request rejected.", http.StatusForbidden)
		return
	}
	var input struct{ Version string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input); err != nil {
		http.Error(w, "Check for a current update and try again.", http.StatusBadRequest)
		return
	}
	session.mu.Lock()
	if session.busy || session.updating || session.updateReady == nil {
		session.mu.Unlock()
		http.Error(w, "Wait for the current setup task to finish, then try again.", http.StatusConflict)
		return
	}
	session.updating = true
	session.mu.Unlock()

	update, err := currentSetupUpdate(r.Context())
	if err == nil && (!update.Available || input.Version != update.Latest) {
		err = errors.New("The available version changed. Check for updates again.")
	}
	if err == nil {
		err = installSetupUpdate(r.Context(), update)
	}
	if err != nil {
		session.mu.Lock()
		session.updating = false
		session.mu.Unlock()
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	if flush, ok := w.(http.Flusher); ok {
		flush.Flush()
	}
	close(session.updateReady)
}
