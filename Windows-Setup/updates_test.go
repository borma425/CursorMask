package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (transport releaseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestSetupUpdateDiscoversVerifiedPlatformAsset(t *testing.T) {
	const repository = "example/Setup"
	const assetName = "CCursor-Setup-Linux-x64"
	asset := setupReleaseAsset{Name: assetName, State: "uploaded", Digest: "sha256:" + strings.Repeat("a", 64), Size: 10 << 20}
	client := &http.Client{Transport: releaseTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.String() != "https://api.github.com/repos/example/Setup/releases/latest" {
			t.Fatalf("unexpected release request: %s %s", req.Method, req.URL)
		}
		release := setupRelease{Tag: "v1.11.0", Assets: []setupReleaseAsset{asset}}
		data, _ := json.Marshal(release)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})}
	for _, tc := range []struct {
		name, current, assetName string
		available, wantError     bool
	}{
		{"newer", "1.9.0", assetName, true, false},
		{"same", "1.11.0", assetName, false, false},
		{"older", "1.12.0", assetName, false, false},
		{"wrong platform", "1.9.0", "CCursor-Setup-arm64.exe", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := checkSetupUpdate(context.Background(), client, repository, tc.current, tc.assetName)
			if tc.wantError {
				if err == nil {
					t.Fatal("accepted a release without the requested platform")
				}
				return
			}
			if err != nil || got.Available != tc.available || !got.Configured || got.Current != tc.current {
				t.Fatalf("unexpected check: %+v %v", got, err)
			}
			if tc.available && (got.asset != asset || got.url != "https://github.com/example/Setup/releases/download/v1.11.0/"+assetName) {
				t.Fatal("download does not match the trusted release")
			}
		})
	}
}

func TestSetupUpdateRejectsUnverifiedAssets(t *testing.T) {
	release := setupRelease{Tag: "v2.0.0", Assets: []setupReleaseAsset{{Name: "setup", State: "uploaded", Size: 1024}}}
	if _, err := release.updateFor("1.0.0", "owner/repo", "setup"); err == nil {
		t.Fatal("accepted an asset with no SHA-256 digest")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(executable)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", hash.Sum(nil))
	asset := setupReleaseAsset{Digest: "sha256:" + digest, Size: size}
	if err := verifySetupDownload(executable, digest, asset, runtime.GOOS, runtime.GOARCH); err != nil {
		t.Fatal(err)
	}
	if err := verifySetupDownload(executable, strings.Repeat("0", 64), asset, runtime.GOOS, runtime.GOARCH); err == nil {
		t.Fatal("accepted a mismatched digest")
	}
	if err := verifySetupDownload(executable, digest, asset, runtime.GOOS, "unsupported"); err == nil {
		t.Fatal("accepted a mismatched architecture")
	}
}

func TestSetupUpdateInstallRequiresLocalOrigin(t *testing.T) {
	const address = "127.0.0.1:49100"
	handler := createLocalHandler(&setupSession{updateReady: make(chan struct{})}, address, "/session/")
	request := httptest.NewRequest(http.MethodPost, "http://"+address+"/session/api/update/install", strings.NewReader(`{"version":"2.0.0"}`))
	request.Header.Set("Origin", "https://elsewhere.example")
	request.Header.Set("X-Setup-Request", "1")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("unexpected HTTP status: %d", recorder.Code)
	}
}
