package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestGatewaysImportAndRefreshWithoutOverwritingExistingModels(t *testing.T) {
	ctx := context.Background()
	const key = "fixture-api-key-012345"
	var refreshed atomic.Bool
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		models := []any{map[string]string{"id": "shared-model", "name": "Shared Model"}}
		if refreshed.Load() {
			models[0] = map[string]string{"id": "shared-model", "display_name": "Shared Model v2"}
			models = append(models, map[string]string{"id": "new-model", "display_name": "Invalid name " + key})
		}
		models = append(models, map[string]string{"id": key}, map[string]any{
			"id": "image-renderer", "capabilities": map[string]bool{"image_generation_model": true},
		})
		json.NewEncoder(w).Encode(map[string]any{"data": models})
	}))
	defer remote.Close()

	path := filepath.Join(t.TempDir(), "providers.json")
	store := &gatewayStore{path: path}
	original := []byte(`{"$schemaVersion":4,"other":{"keep":true},"providers":[{"id":"existing","name":"Existing","type":"anthropic","auth":{"kind":"apiKey","value":"existing-test-key"},"models":[],"custom":true}]}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	first := gatewayInput{Name: "First", BaseURL: remote.URL + "/v1/", APIKey: key, Type: "openai-responses"}
	second := gatewayInput{Name: "Second", BaseURL: remote.URL + "/v1", APIKey: key, Type: "openai-chat"}
	for _, input := range []gatewayInput{first, second} {
		got, err := store.sync(ctx, input, false)
		if err != nil || got != (gatewayResult{Added: 1, Found: 1}) {
			t.Fatalf("unexpected import result: %+v %v", got, err)
		}
	}
	doc, err := readGateways(path)
	if err != nil || len(doc.providers) != 3 || !readFields[bool](doc.providers[0], "custom") || readFields[int](doc.fields, "$schemaVersion") != 4 {
		t.Fatal("existing settings were not preserved")
	}
	firstModel := readFields[[]configFields](doc.providers[1], "models")[0]
	secondModel := readFields[[]configFields](doc.providers[2], "models")[0]
	if readFields[string](firstModel, "id") == readFields[string](secondModel, "id") {
		t.Fatal("multiple providers routed the same model to one local ID")
	}
	if readFields[string](firstModel, "displayName") != "Shared Model" {
		t.Fatal("did not import the provider's display name")
	}
	setField(firstModel, "displayName", "shared-model (First)")
	delete(firstModel, "setupDisplayName")
	setField(firstModel, "contextTokenLimit", 32768)
	setField(doc.providers[1], "models", []configFields{firstModel})
	setField(secondModel, "displayName", "My custom name")
	setField(doc.providers[2], "models", []configFields{secondModel})
	setField(doc.fields, "providers", doc.providers)
	if err := store.write(doc); err != nil {
		t.Fatal(err)
	}
	firstID := readFields[string](doc.providers[1], "id")
	refreshed.Store(true)
	for _, expected := range []gatewayResult{{Added: 1, Renamed: 1, Found: 2}, {Found: 2}} {
		got, err := store.sync(ctx, gatewayInput{ID: firstID}, true)
		if err != nil || got != expected {
			t.Fatalf("unexpected refresh result: %+v %v", got, err)
		}
	}
	doc, err = readGateways(path)
	if err != nil || readFields[int](readFields[[]configFields](doc.providers[1], "models")[0], "contextTokenLimit") != 32768 {
		t.Fatal("refresh overwrote an existing model's settings")
	}
	if len(readFields[[]configFields](doc.providers[2], "models")) != 1 {
		t.Fatal("refresh updated the wrong gateway")
	}
	firstModels := readFields[[]configFields](doc.providers[1], "models")
	if readFields[string](firstModels[0], "displayName") != "Shared Model v2" ||
		readFields[string](firstModels[1], "displayName") != "new-model" {
		t.Fatal("refresh failed to migrate an old generated label or used an unsafe label")
	}
	secondID := readFields[string](doc.providers[2], "id")
	if got, err := store.sync(ctx, gatewayInput{ID: secondID}, true); err != nil || got.Renamed != 0 {
		t.Fatalf("refresh overwrote a custom display name: %+v %v", got, err)
	}
	view, err := store.list()
	if err != nil || len(view) != 3 || view[0].Type != "anthropic" || len(view[1].Models) != 2 || !view[1].HasKey ||
		view[1].Models[0] != "Shared Model v2" || view[2].Models[0] != "My custom name" {
		t.Fatalf("unexpected gateway listing: %v", err)
	}
	wire, _ := json.Marshal(view)
	if bytes.Contains(wire, []byte(key)) || bytes.Contains(wire, []byte("existing-test-key")) {
		t.Fatal("gateway listing returned a key")
	}
	before, _ := os.ReadFile(path)
	first.ID = firstID
	first.APIKey = "incorrect-key"
	if _, err := store.sync(ctx, first, false); err == nil {
		t.Fatal("gateway accepted an invalid key")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("a failed connection replaced working settings")
	}
	first.BaseURL = remote.URL + "/different"
	first.APIKey = ""
	if _, err := store.sync(ctx, first, false); err == nil || !strings.Contains(err.Error(), "new base URL") {
		t.Fatal("a new endpoint reused a saved key without permission")
	}
}

func TestGatewayAPIRejectsCrossOriginChanges(t *testing.T) {
	address := "127.0.0.1:49100"
	store := &gatewayStore{path: filepath.Join(t.TempDir(), "providers.json")}
	handler := createLocalHandler(&setupSession{gateways: store}, address, "/session/")
	r := httptest.NewRequest(http.MethodPost, "http://"+address+"/session/api/gateways/save", strings.NewReader("{}"))
	r.Header.Set("Origin", "http://foreign.example")
	r.Header.Set("X-Setup-Request", "1")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("got HTTP %d", w.Code)
	}
	if _, err := os.Stat(store.path); !os.IsNotExist(err) {
		t.Fatal("foreign site caused a configuration write")
	}
}
