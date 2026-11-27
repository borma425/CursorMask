package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	geminiBaseURL    = "https://generativelanguage.googleapis.com"
	anthropicBaseURL = "https://api.anthropic.com"
)

var (
	errCatalogAuthentication = errors.New("The gateway rejected the API key. Check that it can list models.")
	errCatalogRateLimit      = errors.New("The gateway rate limit was reached. Try again in a moment.")
)

type catalogModel struct {
	id, displayName           string
	contextLimit, outputLimit int
	acceptsImages, usesTools  bool
}

type openAIModel struct {
	ID                  string
	Type                string
	Name                string
	DisplayName         string   `json:"display_name"`
	ContextLength       int      `json:"context_length"`
	MaxOutputTokens     int      `json:"max_output_tokens"`
	SupportedParameters []string `json:"supported_parameters"`
	TopProvider         struct {
		ContextLength       int `json:"context_length"`
		MaxCompletionTokens int `json:"max_completion_tokens"`
	} `json:"top_provider"`
	Architecture struct {
		InputModalities  []string `json:"input_modalities"`
		OutputModalities []string `json:"output_modalities"`
	}
	Capabilities struct {
		ImageGenerationModel bool `json:"image_generation_model"`
	}
}

type geminiCatalogPage struct {
	NextPageToken string
	Models        []struct {
		Name                       string
		DisplayName                string
		SupportedGenerationMethods []string
		InputTokenLimit            int
		OutputTokenLimit           int
	}
}

type anthropicCatalogPage struct {
	HasMore *bool  `json:"has_more"`
	LastID  string `json:"last_id"`
	Data    []struct {
		ID           string
		Type         string
		DisplayName  string `json:"display_name"`
		MaxInput     int    `json:"max_input_tokens"`
		MaxOutput    int    `json:"max_tokens"`
		Capabilities struct {
			ImageInput struct{ Supported bool } `json:"image_input"`
		}
	}
}

func trimEndpoint(base *url.URL, suffix string) *url.URL {
	if !strings.HasSuffix(base.EscapedPath(), suffix) {
		return base
	}
	endpoint := *base
	endpoint.Path = strings.TrimSuffix(base.Path, suffix)
	endpoint.RawPath = strings.TrimSuffix(base.RawPath, suffix)
	return &endpoint
}

func providerBaseURL(kind, value string) (*url.URL, error) {
	if strings.TrimSpace(value) == "" {
		switch kind {
		case "gemini":
			value = geminiBaseURL
		case "anthropic":
			value = anthropicBaseURL
		}
	}
	base, err := gatewayURL(value)
	if err != nil {
		return nil, err
	}
	base = trimEndpoint(base, "/models")
	switch kind {
	case "gemini":
		return trimEndpoint(base, "/v1beta"), nil
	case "anthropic":
		return trimEndpoint(trimEndpoint(base, "/v1/messages"), "/v1"), nil
	case "openai-chat":
		return trimEndpoint(base, "/chat/completions"), nil
	case "openai-responses":
		return trimEndpoint(base, "/responses"), nil
	}
	return base, nil
}

func newCatalogClient() *http.Client {
	return &http.Client{
		Timeout:       12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func discoverGateway(ctx context.Context, client *http.Client, base *url.URL, auth providerAuth, headers map[string]string) (*url.URL, string, []catalogModel, error) {
	ctx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	for _, endpoint := range []struct{ path, kind string }{
		{"/chat/completions", "openai-chat"},
		{"/responses", "openai-responses"},
		{"/v1/messages", "anthropic"},
	} {
		if providerBase := trimEndpoint(base, endpoint.path); providerBase != base {
			models, err := fetchGatewayModels(ctx, client, providerBase, endpoint.kind, auth, headers)
			return providerBase, endpoint.kind, models, err
		}
	}
	var catalogErr error
	for _, kind := range []string{"openai-chat", "anthropic", "gemini"} {
		providerBase, err := providerBaseURL(kind, base.String())
		if err != nil {
			continue
		}
		candidates := []*url.URL{providerBase}
		if kind == "openai-chat" && !strings.HasSuffix(providerBase.Path, "/v1") {
			candidates = append(candidates, providerBase.JoinPath("v1"))
		}
		for _, candidate := range candidates {
			probe, cancel := context.WithTimeout(ctx, 6*time.Second)
			models, err := fetchGatewayModels(probe, client, candidate, kind, auth, headers)
			cancel()
			if err == nil {
				if kind == "openai-chat" {
					kind = "auto"
				}
				return candidate, kind, models, nil
			}
			if errors.Is(err, errCatalogRateLimit) {
				return nil, "", nil, err
			}
			if errors.Is(err, errCatalogAuthentication) {
				catalogErr = err
			}
		}
	}
	if catalogErr == nil {
		catalogErr = errors.New("Could not identify a model catalog at this URL. Check the URL or choose the API type from your provider's documentation.")
	}
	return nil, "", nil, catalogErr
}

func fetchGatewayModels(ctx context.Context, client *http.Client, base *url.URL, kind string, auth providerAuth, headers map[string]string) ([]catalogModel, error) {
	ctx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	var models []catalogModel
	var err error
	switch kind {
	case "gemini":
		models, err = geminiModels(ctx, client, base, auth, headers)
	case "anthropic":
		models, err = anthropicModels(ctx, client, base, auth, headers)
	default:
		models, err = openAIModels(ctx, client, base, auth, headers)
	}
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool)
	found := make([]catalogModel, 0, len(models))
	for _, model := range models {
		if modelIdentifier.MatchString(model.id) && !containsCredential(model.id, auth.Value) && !known[model.id] {
			model.displayName = strings.TrimSpace(model.displayName)
			if model.displayName == "" || len(model.displayName) > 512 ||
				strings.ContainsFunc(model.displayName, unicode.IsControl) || containsCredential(model.displayName, auth.Value) {
				model.displayName = model.id
			}
			found = append(found, model)
			known[model.id] = true
		}
	}
	if len(found) == 0 {
		return nil, errors.New("The gateway returned no compatible chat models to import.")
	}
	if len(found) > 1500 {
		return nil, errors.New("The gateway returned more than 1,500 models. Choose an endpoint with a smaller catalog.")
	}
	return found, nil
}

func openAIModels(ctx context.Context, client *http.Client, base *url.URL, auth providerAuth, headers map[string]string) ([]catalogModel, error) {
	endpoint := base.JoinPath("models")
	var result struct {
		Data    []openAIModel
		HasMore *bool `json:"has_more"`
	}
	if err := requestCatalog(ctx, client, endpoint, "Authorization", "Bearer "+auth.Value, headers, &result); err != nil {
		return nil, err
	}
	if result.Data == nil {
		return nil, errors.New("The gateway did not return an OpenAI-compatible model list.")
	}
	var models []catalogModel
	for _, model := range result.Data {
		if result.HasMore != nil && model.Type == "model" && model.DisplayName != "" {
			return nil, errors.New("The gateway returned an Anthropic model list. Choose the Anthropic API type.")
		}
		if model.Capabilities.ImageGenerationModel ||
			(len(model.Architecture.OutputModalities) > 0 && !slices.Contains(model.Architecture.OutputModalities, "text")) {
			continue
		}
		models = append(models, catalogModel{
			id:            model.ID,
			displayName:   cmp.Or(strings.TrimSpace(model.DisplayName), model.Name),
			contextLimit:  usableLimit(64000, model.TopProvider.ContextLength, model.ContextLength),
			outputLimit:   usableLimit(8192, model.TopProvider.MaxCompletionTokens, model.MaxOutputTokens),
			acceptsImages: slices.Contains(model.Architecture.InputModalities, "image"),
			usesTools:     model.SupportedParameters == nil || slices.Contains(model.SupportedParameters, "tools"),
		})
	}
	return models, nil
}

func anthropicModels(ctx context.Context, client *http.Client, base *url.URL, auth providerAuth, headers map[string]string) ([]catalogModel, error) {
	endpoint := base.JoinPath("v1", "models")
	query := endpoint.Query()
	query.Set("limit", "100")
	visited := make(map[string]bool)
	var models []catalogModel
	for page := 0; page < 16; page++ {
		endpoint.RawQuery = query.Encode()
		var result anthropicCatalogPage
		authHeader, credential := "x-api-key", auth.Value
		if auth.Kind == "token" {
			authHeader, credential = "Authorization", "Bearer "+auth.Value
		}
		if err := requestCatalog(ctx, client, endpoint, authHeader, credential, headers, &result); err != nil {
			return nil, err
		}
		if result.Data == nil || result.HasMore == nil {
			return nil, errors.New("The gateway did not return an Anthropic model list.")
		}
		for _, model := range result.Data {
			if model.Type == "model" {
				models = append(models, catalogModel{
					id:            model.ID,
					displayName:   model.DisplayName,
					contextLimit:  usableLimit(64000, model.MaxInput),
					outputLimit:   usableLimit(8192, model.MaxOutput),
					acceptsImages: model.Capabilities.ImageInput.Supported,
					usesTools:     true,
				})
			}
		}
		if !*result.HasMore {
			return models, nil
		}
		if result.LastID == "" || len(result.LastID) > 4096 || visited[result.LastID] {
			break
		}
		visited[result.LastID] = true
		query.Set("after_id", result.LastID)
	}
	return nil, errors.New("The Anthropic API did not finish listing models. Try refreshing again.")
}

func geminiModels(ctx context.Context, client *http.Client, base *url.URL, auth providerAuth, headers map[string]string) ([]catalogModel, error) {
	endpoint := base.JoinPath("v1beta", "models")
	tokens := make(map[string]bool)
	var token string
	var models []catalogModel
	for page := 0; page < 16; page++ {
		query := endpoint.Query()
		query.Set("pageSize", "100")
		if token != "" {
			query.Set("pageToken", token)
		}
		endpoint.RawQuery = query.Encode()
		var result geminiCatalogPage
		if err := requestCatalog(ctx, client, endpoint, "x-goog-api-key", auth.Value, headers, &result); err != nil {
			return nil, err
		}
		if result.Models == nil {
			return nil, errors.New("The gateway did not return a Gemini model list.")
		}
		for _, model := range result.Models {
			id := strings.TrimPrefix(model.Name, "models/")
			if slices.Contains(model.SupportedGenerationMethods, "generateContent") && isGeminiChatModel(id) {
				models = append(models, catalogModel{
					id:           id,
					displayName:  model.DisplayName,
					contextLimit: usableLimit(64000, model.InputTokenLimit),
					outputLimit:  usableLimit(8192, model.OutputTokenLimit),
					usesTools:    true,
				})
			}
		}
		token = result.NextPageToken
		if token == "" {
			return models, nil
		}
		if tokens[token] || len(token) > 4096 {
			break
		}
		tokens[token] = true
	}
	return nil, errors.New("Gemini did not finish listing models. Try refreshing again.")
}

func isGeminiChatModel(id string) bool {
	if !strings.HasPrefix(id, "gemini-") {
		return true
	}
	for _, part := range strings.Split(id, "-") {
		switch part {
		case "image", "tts", "embedding", "audio", "live", "robotics", "computer":
			return false
		}
	}
	return true
}

func usableLimit(fallback int, advertised ...int) int {
	for _, limit := range advertised {
		if limit > 0 && limit <= 2147483647 {
			return limit
		}
	}
	return fallback
}

func requestCatalog(ctx context.Context, client *http.Client, endpoint *url.URL, authHeader, credential string, headers map[string]string, target any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return errors.New("The gateway models URL is invalid.")
	}
	for key, value := range headers {
		switch strings.ToLower(key) {
		case "authorization", "x-api-key", "x-goog-api-key", "cookie":
			continue
		}
		request.Header.Set(key, value)
	}
	if _, native := target.(*anthropicCatalogPage); native && request.Header.Get("anthropic-version") == "" {
		request.Header.Set("anthropic-version", "2023-06-01")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set(authHeader, credential)
	response, err := client.Do(request)
	if err != nil {
		return errors.New("Could not connect to the gateway. Check the base URL and try again.")
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(target); err != nil {
			return errors.New("The gateway returned an unreadable model list.")
		}
		return nil
	case http.StatusBadRequest:
		return errors.New("The gateway rejected the models request. Check the key, API type, and base URL.")
	case http.StatusUnauthorized, http.StatusForbidden:
		return errCatalogAuthentication
	case http.StatusNotFound:
		return errors.New("The gateway's models endpoint was not found. Check the API type and base URL.")
	case http.StatusTooManyRequests:
		return errCatalogRateLimit
	default:
		return fmt.Errorf("The gateway could not list models (HTTP %d). Check the base URL and try again.", response.StatusCode)
	}
}
