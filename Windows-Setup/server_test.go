package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSetupRequiresItsLocalSessionAndOrigin(t *testing.T) {
	address := "127.0.0.1:49100"
	prefix := "/session/"
	handler := createLocalHandler(new(setupSession), address, prefix)
	for _, path := range []string{"/api/state", prefix + "api/install"} {
		request := httptest.NewRequest(http.MethodPost, "http://"+address+path, strings.NewReader("{}"))
		request.Header.Set("Origin", "http://foreign.example")
		request.Header.Set("X-Setup-Request", "1")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code == http.StatusAccepted {
			t.Fatalf("allowed action from a foreign origin at %s", path)
		}
	}
	request := httptest.NewRequest(http.MethodGet, "http://foreign.example"+prefix, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatal("allowed a foreign Host header")
	}
}

func TestWebsiteOpensOnlyTheEmbeddedDestination(t *testing.T) {
	for _, tc := range []struct {
		name, query, body string
		status            int
	}{
		{"plain request", "", "", http.StatusNoContent},
		{"destination query", "?url=https://elsewhere.example/", "", http.StatusBadRequest},
		{"destination body", "", `{"url":"https://elsewhere.example/"}`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/session/api/website"+tc.query, strings.NewReader(tc.body))
			response := httptest.NewRecorder()
			var destination string
			serveProjectWebsite(response, request, func(url string) error {
				destination = url
				return nil
			})
			if response.Code != tc.status {
				t.Fatalf("expected status %d, got %d", tc.status, response.Code)
			}
			if (tc.status == http.StatusNoContent && destination != "https://borminto.com/") ||
				(tc.status != http.StatusNoContent && destination != "") {
				t.Fatalf("unexpected browser destination %q", destination)
			}
		})
	}
	const address = "127.0.0.1:49100"
	handler := createLocalHandler(new(setupSession), address, "/session/")
	request := httptest.NewRequest(http.MethodPost, "http://"+address+"/session/api/website", nil)
	request.Header.Set("Origin", "https://elsewhere.example")
	request.Header.Set("X-Setup-Request", "1")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected a foreign website request to be blocked, got %d", response.Code)
	}
}

func TestExistingInstallationOffersOpen(t *testing.T) {
	session := &setupSession{found: inventory{cursors: []cursorInstall{{version: "3.24.12", extension: "0.0.17", state: patched}}}}
	view := session.view()
	if !view.CanOpen || view.CanInstall || view.Phase != "ready" {
		t.Fatalf("incorrect existing install state: %+v", view)
	}
	handler := createLocalHandler(session, "127.0.0.1:49100", "/session/")
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:49100/session/", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "<title>CursorMask</title>") ||
		!strings.Contains(response.Body.String(), "System diagnostics") {
		t.Fatal("shared desktop UI was not served")
	}
	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:49100/session/api/state", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var state viewState
	if response.Code != http.StatusOK || json.NewDecoder(response.Body).Decode(&state) != nil || state.SetupVersion != setupVersion {
		t.Fatal("desktop UI did not receive the running build version")
	}
}
