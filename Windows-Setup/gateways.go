package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode"
)

type gatewayStore struct {
	path string
	mu   sync.Mutex
}

type configFields map[string]json.RawMessage

type gatewayDocument struct {
	fields    configFields
	providers []configFields
	original  []byte
}

type gatewayInput struct {
	ID         string
	Name       string
	BaseURL    string
	Type       string
	APIKey     string
	Provider   string
	Deployment string
}

type gatewayView struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	BaseURL    string   `json:"base_url"`
	Type       string   `json:"type"`
	HasKey     bool     `json:"has_key"`
	Models     []string `json:"models"`
	Provider   string   `json:"provider"`
	Deployment string   `json:"deployment,omitempty"`
}

type gatewayResult struct {
	Added        int    `json:"added"`
	Renamed      int    `json:"renamed,omitempty"`
	Found        int    `json:"found"`
	NeedsAPIType bool   `json:"needs_api_type,omitempty"`
	BaseURL      string `json:"base_url,omitempty"`
}

type providerAuth struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

var modelIdentifier = regexp.MustCompile("^[A-Za-z0-9_][A-Za-z0-9_.:/@+~-]{0,254}$")

func gatewayProvider(entry configFields) string {
	switch readFields[string](entry, "type") {
	case "anthropic":
		return "anthropic"
	case "gemini":
		return "google"
	}
	switch readFields[string](entry, "setupProvider") {
	case "azure":
		return "azure"
	case "bedrock":
		return "bedrock"
	}
	return "openai"
}

func readFields[T any](fields configFields, name string) T {
	var value T
	json.Unmarshal(fields[name], &value)
	return value
}

func setField(fields configFields, name string, value any) {
	fields[name], _ = json.Marshal(value)
}

func readGateways(path string) (gatewayDocument, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return gatewayDocument{fields: configFields{"$schemaVersion": json.RawMessage("1")}}, nil
	}
	if err != nil {
		return gatewayDocument{}, errors.New("Could not open the Cursor++ provider settings.")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 8<<20))
	var document gatewayDocument
	if err != nil || json.Unmarshal(data, &document.fields) != nil || document.fields == nil ||
		json.Unmarshal(document.fields["providers"], &document.providers) != nil || document.providers == nil {
		return gatewayDocument{}, errors.New("Cursor++ provider settings could not be read. Check the JSON file in Cursor++ before saving.")
	}
	document.original = data
	return document, nil
}

func (document gatewayDocument) find(id string) configFields {
	for _, entry := range document.providers {
		if readFields[string](entry, "id") == id {
			return entry
		}
	}
	return nil
}

func compatibleGateway(kind string) bool {
	switch kind {
	case "openai-responses", "openai-chat", "gemini", "anthropic":
		return true
	}
	return false
}

func containsCredential(value, credential string) bool {
	return credential != "" && (value == credential || (len(credential) >= 12 && strings.Contains(value, credential)))
}

func gatewayURL(value string) (*url.URL, error) {
	value = strings.TrimSpace(value)
	parsed, err := url.Parse(value)
	if err != nil || len(value) > 2048 || parsed.Hostname() == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		strings.ContainsAny(value, "\\#") {
		return nil, errors.New("Enter a base URL such as https://gateway.example/v1. Keep credentials and query parameters out of the URL.")
	}
	if parsed.Scheme != "https" {
		host := parsed.Hostname()
		ip := net.ParseIP(host)
		if parsed.Scheme != "http" || (!strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback())) {
			return nil, errors.New("Use HTTPS for remote gateways. HTTP is available for gateways on this PC.")
		}
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawPath = strings.TrimRight(parsed.RawPath, "/")
	return parsed, nil
}

func (store *gatewayStore) list() ([]gatewayView, error) {
	document, err := readGateways(store.path)
	if err != nil {
		return nil, err
	}
	views := []gatewayView{}
	for _, entry := range document.providers {
		kind := readFields[string](entry, "type")
		if !compatibleGateway(kind) {
			continue
		}
		auth := readFields[providerAuth](entry, "auth")
		safeText := func(value string) string {
			if containsCredential(value, auth.Value) {
				return ""
			}
			return value
		}
		view := gatewayView{
			ID: safeText(readFields[string](entry, "id")), Name: safeText(readFields[string](entry, "name")),
			Type: kind, HasKey: auth.Value != "", Models: []string{},
			Provider: gatewayProvider(entry), Deployment: safeText(readFields[string](entry, "setupDeployment")),
		}
		if base, err := providerBaseURL(kind, readFields[string](entry, "baseUrl")); err == nil {
			view.BaseURL = safeText(base.String())
		}
		for _, model := range readFields[[]configFields](entry, "models") {
			name := safeText(readFields[string](model, "displayName"))
			if name == "" {
				name = safeText(readFields[string](model, "apiModel"))
			}
			if name != "" {
				view.Models = append(view.Models, name)
			}
		}
		if view.ID != "" {
			views = append(views, view)
		}
	}
	return views, nil
}

func (store *gatewayStore) sync(ctx context.Context, input gatewayInput, refreshOnly bool) (gatewayResult, error) {
	store.mu.Lock()
	defer store.mu.Unlock()

	document, err := readGateways(store.path)
	if err != nil {
		return gatewayResult{}, err
	}
	entry := document.find(input.ID)
	if input.ID != "" && (entry == nil || !compatibleGateway(readFields[string](entry, "type"))) {
		return gatewayResult{}, errors.New("This gateway is no longer available. Reload the gateway list.")
	}
	previousName := readFields[string](entry, "name")
	auth := readFields[providerAuth](entry, "auth")
	headers := readFields[map[string]string](entry, "headers")
	existingURL := readFields[string](entry, "baseUrl")
	if refreshOnly {
		input.Name = previousName
		input.Type = readFields[string](entry, "type")
		input.BaseURL = existingURL
		input.APIKey = ""
		input.Provider = gatewayProvider(entry)
		input.Deployment = readFields[string](entry, "setupDeployment")
	}
	switch input.Provider {
	case "anthropic":
		input.Type = "anthropic"
	case "google":
		input.Type = "gemini"
	case "", "auto", "openai", "azure", "bedrock":
	default:
		return gatewayResult{}, errors.New("Choose a supported provider.")
	}
	if !compatibleGateway(input.Type) && input.Type != "auto" {
		return gatewayResult{}, errors.New("Choose Auto-detect or a supported API type.")
	}
	if entry == nil && strings.TrimSpace(input.BaseURL) == "" {
		return gatewayResult{}, errors.New("Enter the API URL supplied by your provider.")
	}
	base, err := providerBaseURL(input.Type, input.BaseURL)
	if err != nil {
		return gatewayResult{}, err
	}
	if input.Provider == "azure" {
		input.Deployment = strings.TrimSpace(input.Deployment)
		if !modelIdentifier.MatchString(input.Deployment) {
			return gatewayResult{}, errors.New("Enter the Azure deployment name from your resource.")
		}
		if base.Path == "" {
			base = base.JoinPath("openai", "v1")
		}
	}
	if input.Provider == "bedrock" && base.Path == "" {
		base = base.JoinPath("v1")
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 128 || strings.ContainsFunc(input.Name, unicode.IsControl) {
		return gatewayResult{}, errors.New("Enter a gateway name with up to 128 characters.")
	}
	if readFields[string](entry, "proxyUrl") != "" {
		return gatewayResult{}, errors.New("This gateway uses a custom proxy. Manage it from the Cursor++ panel.")
	}
	for _, other := range document.providers {
		if readFields[string](other, "id") != input.ID && strings.EqualFold(input.Name, readFields[string](other, "name")) {
			return gatewayResult{}, errors.New("A gateway already uses that name. Choose a different name.")
		}
	}
	previousBase, _ := providerBaseURL(readFields[string](entry, "type"), existingURL)
	if entry != nil && (previousBase == nil || previousBase.String() != base.String()) {
		if strings.TrimSpace(input.APIKey) == "" {
			return gatewayResult{}, errors.New("Enter the API key for the new base URL.")
		}
		if len(headers) > 0 {
			return gatewayResult{}, errors.New("This gateway has custom headers. Change its base URL from the Cursor++ panel.")
		}
	}
	if key := strings.TrimSpace(input.APIKey); key != "" {
		auth = providerAuth{Kind: "apiKey", Value: key}
	}
	if auth.Value == "" || len(auth.Value) > 8192 ||
		strings.ContainsFunc(auth.Value, func(r rune) bool { return r < 33 || r > 126 }) ||
		containsCredential(base.String(), auth.Value) || containsCredential(input.Name, auth.Value) || containsCredential(input.Deployment, auth.Value) {
		return gatewayResult{}, errors.New("Enter a valid API key in the API key field.")
	}
	client := newCatalogClient()
	var catalog []catalogModel
	if input.Type == "auto" {
		base, input.Type, catalog, err = discoverGateway(ctx, client, base, auth, headers)
	} else {
		catalog, err = fetchGatewayModels(ctx, client, base, input.Type, auth, headers)
	}
	if err != nil {
		return gatewayResult{}, err
	}
	if input.Type == "auto" && input.Provider == "openai" && strings.EqualFold(base.Host, "api.openai.com") && base.Scheme == "https" {
		input.Type = "openai-responses"
	}
	if input.Type == "auto" && input.Provider == "azure" {
		input.Type = "openai-chat"
	}
	if (input.Provider == "azure" || input.Provider == "bedrock") && (input.Type == "anthropic" || input.Type == "gemini") {
		return gatewayResult{}, errors.New("Use the provider's OpenAI-compatible endpoint for this connection.")
	}
	if input.Type == "auto" {
		return gatewayResult{Found: len(catalog), NeedsAPIType: true, BaseURL: base.String()}, nil
	}
	if input.Provider == "azure" {
		deployment := catalogModel{id: input.Deployment, displayName: input.Deployment, contextLimit: 64000, outputLimit: 8192, usesTools: true}
		for _, model := range catalog {
			if model.id == input.Deployment {
				deployment = model
				break
			}
		}
		catalog = []catalogModel{deployment}
	}
	if entry == nil {
		token := sha256.Sum256([]byte(input.Name + "\x00" + base.String()))
		id := fmt.Sprintf("gateway-%x", token[:8])
		if document.find(id) != nil {
			return gatewayResult{}, errors.New("The gateway already exists. Edit it from the gateway list.")
		}
		entry = configFields{}
		setField(entry, "id", id)
		document.providers = append(document.providers, entry)
	}
	setField(entry, "name", input.Name)
	setField(entry, "type", input.Type)
	setField(entry, "baseUrl", base.String())
	setField(entry, "auth", auth)
	delete(entry, "setupProvider")
	delete(entry, "setupDeployment")
	if input.Provider == "azure" || input.Provider == "bedrock" {
		setField(entry, "setupProvider", input.Provider)
	}
	models := readFields[[]configFields](entry, "models")
	if input.Provider == "azure" {
		setField(entry, "setupDeployment", input.Deployment)
		selected := models[:0]
		for _, model := range models {
			if readFields[string](model, "apiModel") == input.Deployment {
				selected = append(selected, model)
			}
		}
		models = selected
	}
	used := make(map[string]bool)
	for _, provider := range document.providers {
		for _, model := range readFields[[]configFields](provider, "models") {
			used[readFields[string](model, "id")] = true
		}
	}
	currentModels := make(map[string]configFields)
	for _, model := range models {
		currentModels[readFields[string](model, "apiModel")] = model
	}

	result := gatewayResult{Found: len(catalog)}
	for _, item := range catalog {
		apiID := item.id
		if existing := currentModels[apiID]; existing != nil {
			name := readFields[string](existing, "displayName")
			lastAutomaticName := readFields[string](existing, "setupDisplayName")
			oldDefault := lastAutomaticName == "" && strings.HasPrefix(readFields[string](existing, "id"), "gateway-model-") &&
				name == apiID+" ("+previousName+")"
			if name != item.displayName && (name == lastAutomaticName || oldDefault) {
				setField(existing, "displayName", item.displayName)
				setField(existing, "setupDisplayName", item.displayName)
				result.Renamed++
			}
			continue
		}
		token := sha256.Sum256([]byte(readFields[string](entry, "id") + "\x00" + apiID))
		id := fmt.Sprintf("gateway-model-%x", token[:12])
		if used[id] {
			return gatewayResult{}, errors.New("A model already uses the generated ID. Check the Cursor++ provider settings.")
		}
		model := configFields{}
		setField(model, "id", id)
		setField(model, "apiModel", apiID)
		setField(model, "displayName", item.displayName)
		setField(model, "setupDisplayName", item.displayName)
		setField(model, "defaultOn", true)
		setField(model, "supportsAgent", item.usesTools)
		setField(model, "thinking", false)
		setField(model, "contextTokenLimit", item.contextLimit)
		setField(model, "maxOutputTokens", item.outputLimit)
		if item.acceptsImages {
			setField(model, "supportsImages", true)
		}
		models = append(models, model)
		used[id] = true
		result.Added++
	}
	if refreshOnly && result.Added == 0 && result.Renamed == 0 {
		return result, nil
	}
	setField(entry, "models", models)
	setField(document.fields, "providers", document.providers)
	if err := store.write(document); err != nil {
		return gatewayResult{}, err
	}
	return result, nil
}

func (store *gatewayStore) write(document gatewayDocument) error {
	var contents bytes.Buffer
	encoder := json.NewEncoder(&contents)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(document.fields); err != nil {
		return errors.New("Could not prepare the Cursor++ provider settings.")
	}
	if bytes.Equal(document.original, contents.Bytes()) {
		return nil
	}
	directory := filepath.Dir(store.path)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return errors.New("Could not open the Cursor++ configuration directory.")
	}
	temporary, err := os.CreateTemp(directory, ".setup-providers-")
	if err != nil {
		return errors.New("Could not create a private provider settings file.")
	}
	defer os.Remove(temporary.Name())
	_, err = temporary.Write(contents.Bytes())
	if err == nil {
		err = temporary.Sync()
	}
	closeErr := temporary.Close()
	if err != nil || closeErr != nil {
		return errors.New("Could not save the Cursor++ provider settings.")
	}
	current, readErr := os.ReadFile(store.path)
	if (readErr != nil && !errors.Is(readErr, os.ErrNotExist)) || !bytes.Equal(current, document.original) {
		return errors.New("Cursor++ provider settings changed while the gateway was being checked. Refresh the list and try again.")
	}
	if err = os.Rename(temporary.Name(), store.path); err != nil {
		return errors.New("Could not replace the Cursor++ provider settings. Close any editor using the file and try again.")
	}
	return nil
}

func serveGateways(store *gatewayStore, origin, path string, w http.ResponseWriter, r *http.Request) {
	if store == nil {
		http.Error(w, "Gateway settings are unavailable.", http.StatusServiceUnavailable)
		return
	}
	if r.Method == http.MethodGet && path == "api/gateways" {
		list, err := store.list()
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(list)
		return
	}
	if r.Method != http.MethodPost || r.Header.Get("Origin") != origin || r.Header.Get("X-Setup-Request") != "1" {
		http.Error(w, "Local setup request rejected.", http.StatusForbidden)
		return
	}
	if path != "api/gateways/save" && path != "api/gateways/refresh" {
		http.NotFound(w, r)
		return
	}
	var input gatewayInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&input); err != nil {
		http.Error(w, "Check the gateway information and try again.", http.StatusBadRequest)
		return
	}
	refresh := path == "api/gateways/refresh"
	if refresh && input.ID == "" {
		http.Error(w, "Choose a gateway to refresh.", http.StatusBadRequest)
		return
	}
	result, err := store.sync(r.Context(), input, refresh)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}
