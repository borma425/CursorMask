package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestGeminiGatewayImportsPaginatedChatModelsAndLimits(t *testing.T) {
	const key = "gemini-fixture-key"
	pages := make(chan string, 4)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Header.Get("x-goog-api-key") != key || request.Header.Get("Authorization") != "" ||
			request.URL.Path != "/v1beta/models" || request.URL.Query().Get("pageSize") != "100" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		token := request.URL.Query().Get("pageToken")
		pages <- token
		if token == "" {
			io.WriteString(w, `{"nextPageToken":"next/+=?","models":[{"name":"models/gemini-2.5-flash","displayName":"Gemini 2.5 Flash","inputTokenLimit":1048576,"outputTokenLimit":65536,"supportedGenerationMethods":["generateContent"]},{"name":"models/gemini-embedding","supportedGenerationMethods":["embedContent"]},{"name":"models/gemini-2.5-flash-image","supportedGenerationMethods":["generateContent"]}]}`)
		} else {
			io.WriteString(w, `{"models":[{"name":"models/vendor-chat-pro","inputTokenLimit":1048576,"outputTokenLimit":8192,"supportedGenerationMethods":["generateContent"]}]}`)
		}
	}))
	defer remote.Close()

	store := &gatewayStore{path: filepath.Join(t.TempDir(), "providers.json")}
	result, err := store.sync(context.Background(), gatewayInput{Name: "Gemini", BaseURL: remote.URL + "/v1beta/models", Type: "auto", APIKey: key}, false)
	if err != nil || result.Added != 2 {
		t.Fatalf("Gemini import result: %+v %v", result, err)
	}
	if len(pages) != 2 || <-pages != "" || <-pages != "next/+=?" {
		t.Fatal("expected Gemini catalog pages to be fetched in order")
	}
	document, err := readGateways(store.path)
	if err != nil {
		t.Fatal(err)
	}
	provider := document.providers[0]
	models := readFields[[]configFields](provider, "models")
	if readFields[string](provider, "type") != "gemini" || len(models) != 2 ||
		readFields[string](provider, "baseUrl") != remote.URL ||
		readFields[string](models[0], "apiModel") != "gemini-2.5-flash" ||
		readFields[string](models[0], "displayName") != "Gemini 2.5 Flash" ||
		readFields[int](models[0], "contextTokenLimit") != 1048576 ||
		readFields[int](models[0], "maxOutputTokens") != 65536 ||
		readFields[string](models[1], "apiModel") != "vendor-chat-pro" {
		t.Fatal("Cursor++ Gemini settings do not match the catalog")
	}
}

func TestAnthropicGatewayDiscoversNativePaginatedCatalog(t *testing.T) {
	const key = "anthropic-fixture-key"
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/proxy/v1/models" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if request.Header.Get("x-api-key") != key || request.Header.Get("anthropic-version") != "2023-06-01" ||
			request.Header.Get("Authorization") != "" || request.URL.Query().Get("limit") != "100" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch request.URL.Query().Get("after_id") {
		case "":
			io.WriteString(w, `{"has_more":true,"last_id":"claude-first","data":[{"type":"model","id":"claude-first","display_name":"Claude First","max_input_tokens":200000,"max_tokens":32768,"capabilities":{"image_input":{"supported":true}}}]}`)
		case "claude-first":
			io.WriteString(w, `{"has_more":false,"last_id":"claude-second","data":[{"type":"model","id":"claude-second"}]}`)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer remote.Close()
	store := &gatewayStore{path: filepath.Join(t.TempDir(), "providers.json")}
	input := gatewayInput{Name: "Claude", BaseURL: remote.URL + "/proxy/v1", Type: "auto", APIKey: key}
	result, err := store.sync(context.Background(), input, false)
	if err != nil || result != (gatewayResult{Added: 2, Found: 2}) {
		t.Fatalf("unexpected Claude import: %+v %v", result, err)
	}
	doc, err := readGateways(store.path)
	if err != nil {
		t.Fatal(err)
	}
	provider := doc.providers[0]
	models := readFields[[]configFields](provider, "models")
	if readFields[string](provider, "type") != "anthropic" || readFields[string](provider, "baseUrl") != remote.URL+"/proxy" ||
		readFields[string](models[0], "apiModel") != "claude-first" || readFields[string](models[1], "apiModel") != "claude-second" ||
		readFields[string](models[0], "displayName") != "Claude First" || readFields[string](models[1], "displayName") != "claude-second" ||
		readFields[int](models[0], "contextTokenLimit") != 200000 || readFields[int](models[0], "maxOutputTokens") != 32768 ||
		!readFields[bool](models[0], "supportsImages") {
		t.Fatal("Cursor++ Anthropic settings do not match the catalog")
	}
}

func TestOpenAIGatewayDiscoversCustomBaseAndPreservesModelIDs(t *testing.T) {
	const list = `{"data":[{"id":"anthropic/claude-sonnet","context_length":131072,"supported_parameters":["tools"],"top_provider":{"context_length":65536,"max_completion_tokens":4096},"architecture":{"input_modalities":["text","image"],"output_modalities":["text"]}},{"id":"vendor/codex"},{"id":"vendor/no-tools","supported_parameters":["temperature"]},{"id":"vendor/image","supported_parameters":["tools"],"architecture":{"output_modalities":["image"]}}]}`
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/custom/v1/models" || request.Method != http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if request.Header.Get("Authorization") != "Bearer gateway-fixture-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		io.WriteString(w, list)
	}))
	defer remote.Close()
	store := &gatewayStore{path: filepath.Join(t.TempDir(), "providers.json")}
	input := gatewayInput{Name: "Any provider", BaseURL: remote.URL + "/custom", Type: "auto", APIKey: "gateway-fixture-key"}
	got, err := store.sync(context.Background(), input, false)
	resolved := remote.URL + "/custom/v1"
	if err != nil || got != (gatewayResult{NeedsAPIType: true, BaseURL: resolved, Found: 3}) {
		t.Fatalf("unexpected catalog discovery: %+v %v", got, err)
	}
	if _, err := os.Stat(store.path); !os.IsNotExist(err) {
		t.Fatal("the app saved a provider before resolving its API type")
	}
	input.Type, input.BaseURL = "openai-chat", resolved
	got, err = store.sync(context.Background(), input, false)
	if err != nil || got != (gatewayResult{Added: 3, Found: 3}) {
		t.Fatalf("unexpected catalog import: %+v %v", got, err)
	}
	input = gatewayInput{Name: "Another provider", BaseURL: resolved + "/responses", Type: "auto", APIKey: "gateway-fixture-key"}
	if got, err = store.sync(context.Background(), input, false); err != nil || got.Added != 3 || got.NeedsAPIType {
		t.Fatalf("unexpected Responses import: %+v %v", got, err)
	}
	doc, err := readGateways(store.path)
	if err != nil {
		t.Fatal(err)
	}
	models := readFields[[]configFields](doc.providers[0], "models")
	if readFields[string](models[0], "apiModel") != "anthropic/claude-sonnet" || readFields[string](models[1], "apiModel") != "vendor/codex" ||
		readFields[int](models[0], "contextTokenLimit") != 65536 || readFields[int](models[0], "maxOutputTokens") != 4096 ||
		!readFields[bool](models[0], "supportsImages") || !readFields[bool](models[0], "supportsAgent") ||
		readFields[bool](models[2], "supportsAgent") || readFields[string](doc.providers[1], "type") != "openai-responses" {
		t.Fatal("Cursor++ OpenAI-compatible settings do not match the catalog")
	}
}

func TestAutoDiscoveryDoesNotFollowProviderRedirects(t *testing.T) {
	var forwarded atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded.Add(1)
		io.WriteString(w, `{"data":[{"id":"other-model"}]}`)
	}))
	defer other.Close()
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer remote.Close()
	store := &gatewayStore{path: filepath.Join(t.TempDir(), "providers.json")}
	input := gatewayInput{Name: "Redirecting provider", BaseURL: remote.URL, Type: "auto", APIKey: "gateway-fixture-key"}
	if _, err := store.sync(context.Background(), input, false); err == nil {
		t.Fatal("the redirect was treated as a valid catalog")
	}
	if forwarded.Load() != 0 {
		t.Fatal("a request was forwarded outside the configured provider")
	}
	if _, err := os.Stat(store.path); !os.IsNotExist(err) {
		t.Fatal("a failed discovery created a gateway")
	}
}

func TestCloudProviderFieldsUseSupportedOpenAIEndpoints(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer fixture-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch request.URL.Path {
		case "/openai/v1/models", "/v1/models":
			io.WriteString(w, `{"data":[{"id":"example-model"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer remote.Close()
	store := &gatewayStore{path: filepath.Join(t.TempDir(), "providers.json")}
	inputs := []gatewayInput{
		{Name: "Azure", Provider: "azure", Deployment: "dev-deployment", Type: "auto", BaseURL: remote.URL, APIKey: "fixture-key"},
		{Name: "AWS", Provider: "bedrock", Type: "auto", BaseURL: remote.URL + "/v1/chat/completions", APIKey: "fixture-key"},
	}
	for _, input := range inputs {
		result, err := store.sync(context.Background(), input, false)
		if err != nil || result.Added != 1 || result.NeedsAPIType {
			t.Fatalf("unexpected provider import: %+v %v", result, err)
		}
	}
	list, err := store.list()
	if err != nil || len(list) != 2 || list[0].Provider != "azure" || list[0].Deployment != "dev-deployment" ||
		len(list[0].Models) != 1 || list[0].Models[0] != "dev-deployment" || list[0].BaseURL != remote.URL+"/openai/v1" ||
		list[1].Provider != "bedrock" || list[1].Type != "openai-chat" || len(list[1].Models) != 1 || list[1].Models[0] != "example-model" {
		t.Fatalf("unexpected list: %+v %v", list, err)
	}
	for _, entry := range list {
		result, err := store.sync(context.Background(), gatewayInput{ID: entry.ID}, true)
		if err != nil || result.Found != 1 || result.Added != 0 {
			t.Fatalf("unexpected cloud provider refresh: %+v %v", result, err)
		}
	}
}
