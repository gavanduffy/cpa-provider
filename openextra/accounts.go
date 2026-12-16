package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

const (
	accountsPath       = "/plugins/" + pluginID + "/accounts"
	providersPath      = "/plugins/" + pluginID + "/providers"
	configPath         = "/plugins/" + pluginID + "/config"
	testPath           = "/plugins/" + pluginID + "/test"
	speechPath         = "/plugins/" + pluginID + "/audio/speech"
	transcriptionsPath = "/plugins/" + pluginID + "/audio/transcriptions"
	imagesPath         = "/plugins/" + pluginID + "/images/generations"
)

// maxManagementMediaBytes caps direct media uploads through the management
// API (OpenAI allows 25 MB audio files; the extra headroom covers framing).
const maxManagementMediaBytes = 26 << 20

func managementRoutes() []map[string]string {
	paths := []string{accountsPath, providersPath, configPath, testPath, speechPath, transcriptionsPath, imagesPath}
	routes := make([]map[string]string, 0, len(paths)*2)
	for _, path := range paths {
		routes = append(routes, map[string]string{"method": http.MethodGet, "path": path})
		routes = append(routes, map[string]string{"method": http.MethodPost, "path": path})
	}
	return routes
}

func maskSecret(secret string) string {
	s := strings.TrimSpace(secret)
	if len(s) == 0 {
		return ""
	}
	if len(s) <= 6 {
		return strings.Repeat("*", len(s))
	}
	return s[:3] + "..." + s[len(s)-4:]
}

type accountSummary struct {
	ID           string            `json:"id"`
	FileName     string            `json:"file_name"`
	Label        string            `json:"label"`
	APIType      string            `json:"api_type"`
	BaseURL      string            `json:"base_url"`
	APIKeyMasked string            `json:"api_key_masked"`
	Organization string            `json:"organization,omitempty"`
	Project      string            `json:"project,omitempty"`
	SpeechModel  string            `json:"speech_model,omitempty"`
	STTModel     string            `json:"stt_model,omitempty"`
	DefaultVoice string            `json:"default_voice,omitempty"`
	Endpoints    map[string]string `json:"endpoints,omitempty"`
	Disabled     bool              `json:"disabled,omitempty"`
	Unavailable  bool              `json:"unavailable,omitempty"`
}

func listOpenExtraAccounts(callbackID string) ([]accountSummary, error) {
	if strings.TrimSpace(callbackID) == "" {
		return []accountSummary{}, nil
	}
	type listResponse struct {
		Files []pluginapi.HostAuthFileEntry `json:"files"`
	}
	var listed listResponse
	if err := hostRPC("host.auth.list", map[string]any{"host_callback_id": callbackID}, &listed); err != nil {
		return nil, err
	}
	accounts := make([]accountSummary, 0, len(listed.Files))
	for _, entry := range listed.Files {
		if entry.Provider != "" && entry.Provider != providerID {
			continue
		}
		summary := accountSummary{
			ID:          entry.ID,
			FileName:    entry.Name,
			Label:       firstNonEmpty(entry.Label, entry.Name, entry.ID),
			Disabled:    entry.Disabled,
			Unavailable: entry.Unavailable,
		}
		if idx := strings.TrimSpace(entry.AuthIndex); idx != "" {
			var got pluginapi.HostAuthGetResponse
			if err := hostRPC("host.auth.get", map[string]any{"host_callback_id": callbackID, "auth_index": idx}, &got); err == nil {
				var c credential
				if json.Unmarshal(got.JSON, &c) == nil {
					if c.Type != "" && c.Type != providerID && c.Type != "openai-compatible" && c.Type != "openai_compatible" {
						continue
					}
					summary.APIType = firstNonEmpty(strings.ToLower(c.APIType), getConfig().APIType)
					summary.BaseURL = firstNonEmpty(c.BaseURL, defaultBaseURLFor(summary.APIType))
					summary.APIKeyMasked = maskSecret(c.APIKey)
					summary.Organization = c.Organization
					summary.Project = c.Project
					summary.SpeechModel = c.SpeechModel
					summary.STTModel = c.STTModel
					summary.DefaultVoice = c.DefaultVoice
					summary.Endpoints = c.Endpoints
					summary.Label = firstNonEmpty(c.Label, summary.Label, summary.BaseURL)
				}
			}
		}
		accounts = append(accounts, summary)
	}
	return accounts, nil
}

// handleAccounts lists or imports/updates OpenExtra provider credentials.
func handleAccounts(req pluginapi.ManagementRequest, callbackID string) (pluginapi.ManagementResponse, error) {
	if req.Method == http.MethodGet {
		accounts, err := listOpenExtraAccounts(callbackID)
		if err != nil {
			accounts = []accountSummary{}
		}
		return managementJSON(http.StatusOK, map[string]any{
			"provider": providerID,
			"accounts": accounts,
			"import":   `POST {"api_key":"...","api_type":"fish","base_url":"https://api.fish.audio"} to this path`,
		}), nil
	}
	if req.Method != http.MethodPost {
		return managementJSON(http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"}), nil
	}
	var body struct {
		FileName     string            `json:"file_name"`
		APIKey       string            `json:"api_key"`
		APIType      string            `json:"api_type"`
		BaseURL      string            `json:"base_url"`
		Organization string            `json:"organization"`
		Project      string            `json:"project"`
		Label        string            `json:"label"`
		SpeechModel  string            `json:"speech_model"`
		STTModel     string            `json:"stt_model"`
		DefaultVoice string            `json:"default_voice"`
		Endpoints    map[string]string `json:"endpoints"`
	}
	if len(req.Body) > 32<<10 || json.Unmarshal(req.Body, &body) != nil {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": "invalid JSON body"}), nil
	}
	apiType := strings.ToLower(strings.TrimSpace(body.APIType))
	if apiType == "" {
		apiType = getConfig().APIType
	}
	if _, err := adaptorFor(apiType); err != nil {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": err.Error()}), nil
	}
	key := strings.TrimSpace(body.APIKey)
	// When editing an existing account by file_name without supplying a new
	// api_key, preserve the previously stored API key.
	if key == "" && strings.TrimSpace(body.FileName) != "" && strings.TrimSpace(callbackID) != "" {
		if existing, err := resolveCredential(strings.TrimSpace(body.FileName), callbackID, nil); err == nil {
			key = existing.APIKey
		}
	}
	if key == "" && adaptorAllowsEmptyKey(apiType) {
		key = "local"
	}
	if key == "" || strings.ContainsAny(key, "\r\n\t ") {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": "api_key is required"}), nil
	}
	base := strings.TrimRight(strings.TrimSpace(body.BaseURL), "/")
	if base == "" {
		base = defaultBaseURLFor(apiType)
	}
	if !strings.HasPrefix(base, "https://") && !strings.HasPrefix(base, "http://") {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": "base_url must be an http(s) URL"}), nil
	}
	endpoints := map[string]string{}
	for k, value := range body.Endpoints {
		k = strings.TrimSpace(k)
		value = strings.TrimSpace(value)
		if k == "" || value == "" {
			continue
		}
		if err := validateEndpointPath(k, value); err != nil {
			return managementJSON(http.StatusBadRequest, map[string]any{"error": err.Error()}), nil
		}
		endpoints[strings.ToLower(k)] = value
	}
	cred := credential{
		Type:         providerID,
		APIKey:       key,
		APIType:      apiType,
		BaseURL:      base,
		Organization: strings.TrimSpace(body.Organization),
		Project:      strings.TrimSpace(body.Project),
		Label:        strings.TrimSpace(body.Label),
		SpeechModel:  strings.TrimSpace(body.SpeechModel),
		STTModel:     strings.TrimSpace(body.STTModel),
		DefaultVoice: strings.TrimSpace(body.DefaultVoice),
		Endpoints:    endpoints,
	}
	storage, _ := json.Marshal(cred)
	fileName := strings.TrimSpace(body.FileName)
	if fileName == "" || strings.ContainsAny(fileName, `/\`) || strings.Contains(fileName, "..") || !strings.HasSuffix(fileName, ".json") {
		fileName = pluginID + "-" + authID(key+"|"+base)[:12] + ".json"
	}
	var saved pluginapi.HostAuthSaveResponse
	if err := hostRPC("host.auth.save", pluginapi.HostAuthSaveRequest{
		Name: fileName,
		JSON: storage,
	}, &saved); err != nil {
		return managementJSON(http.StatusBadGateway, map[string]any{"error": "could not save the credential"}), nil
	}
	return managementJSON(http.StatusCreated, map[string]any{
		"file_name":     saved.Name,
		"path":          saved.Path,
		"label":         firstNonEmpty(cred.Label, base),
		"api_type":      apiType,
		"base_url":      base,
		"speech_model":  cred.SpeechModel,
		"stt_model":     cred.STTModel,
		"default_voice": cred.DefaultVoice,
	}), nil
}

// resolveCredential picks the credential a direct media route should bill.
// The caller may name one explicitly (auth id, label or file name); with a
// single OpenExtra credential on the host it is used without naming one.
func resolveCredential(selector string, callbackID string, sender httpSender) (credential, error) {
	selector = strings.TrimSpace(selector)
	type listResponse struct {
		Files []pluginapi.HostAuthFileEntry `json:"files"`
	}
	var listed listResponse
	if err := hostRPC("host.auth.list", map[string]any{"host_callback_id": callbackID}, &listed); err != nil {
		return credential{}, pluginabi.NewError("auth_error", "could not list credentials", 502)
	}
	candidates := make([]pluginapi.HostAuthFileEntry, 0, len(listed.Files))
	for _, entry := range listed.Files {
		if entry.Disabled || entry.Unavailable {
			continue
		}
		if entry.Provider != "" && entry.Provider != providerID {
			continue
		}
		if selector != "" && entry.ID != selector && entry.Label != selector && entry.Name != selector {
			continue
		}
		candidates = append(candidates, entry)
	}
	if selector != "" && len(candidates) == 0 {
		return credential{}, pluginabi.NewError("invalid_auth", "no matching OpenExtra credential", 404)
	}
	if len(candidates) != 1 {
		if len(candidates) == 0 {
			return credential{}, pluginabi.NewError("invalid_auth", "no OpenExtra credential is configured", 404)
		}
		return credential{}, pluginabi.NewError("invalid_request", "several OpenExtra credentials exist; name one with \"credential\"", 400)
	}
	index := strings.TrimSpace(candidates[0].AuthIndex)
	if index == "" {
		return credential{}, pluginabi.NewError("invalid_auth", "credential has no auth index", 502)
	}
	var got pluginapi.HostAuthGetResponse
	if err := hostRPC("host.auth.get", map[string]any{"host_callback_id": callbackID, "auth_index": index}, &got); err != nil {
		return credential{}, pluginabi.NewError("auth_error", "could not load the credential", 502)
	}
	var typed struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(got.JSON, &typed) != nil || (typed.Type != "" && typed.Type != providerID) {
		return credential{}, pluginabi.NewError("invalid_auth", "credential belongs to another provider", 500)
	}
	return readCredential(got.JSON, nil)
}

// handleMedia dispatches the direct media routes. Speech and images speak
// JSON; transcriptions accept multipart uploads and forward them untouched
// apart from the model stamp.
func handleMedia(req pluginapi.ManagementRequest, callbackID string, sender httpSender) (pluginapi.ManagementResponse, error) {
	if req.Method == http.MethodGet {
		return managementJSON(http.StatusOK, map[string]any{
			"provider": providerID,
			"usage":    "POST an OpenAI-shaped request body to this path",
		}), nil
	}
	if req.Method != http.MethodPost {
		return managementJSON(http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"}), nil
	}
	if len(req.Body) > maxManagementMediaBytes {
		return managementJSON(http.StatusRequestEntityTooLarge, map[string]any{"error": "request body is too large"}), nil
	}
	switch strings.TrimPrefix(req.Path, "/v0/management") {
	case speechPath:
		return handleMediaSpeech(req, callbackID, sender)
	case transcriptionsPath:
		return handleMediaTranscriptions(req, callbackID, sender)
	case imagesPath:
		return handleMediaImages(req, callbackID, sender)
	default:
		return pluginapi.ManagementResponse{StatusCode: http.StatusNotFound, Body: []byte("not found")}, nil
	}
}

// handleMediaSpeech runs one TTS call through the selected credential's
// adaptor (OpenAI, Fish Audio, Breeze TTS, ElevenLabs, Deepgram, Cartesia,
// Groq, xAI, Kokoro, SiliconFlow, DeepInfra, Together, Mistral, Azure) and
// returns the audio bytes with the upstream content type.
func handleMediaSpeech(req pluginapi.ManagementRequest, callbackID string, sender httpSender) (pluginapi.ManagementResponse, error) {
	var body struct {
		Credential     string   `json:"credential"`
		Model          string   `json:"model"`
		Input          string   `json:"input"`
		Text           string   `json:"text"`
		Voice          string   `json:"voice"`
		ReferenceID    string   `json:"reference_id"`
		Language       string   `json:"language"`
		ResponseFormat string   `json:"response_format"`
		Speed          *float64 `json:"speed"`
	}
	if json.Unmarshal(req.Body, &body) != nil {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": "invalid JSON body"}), nil
	}
	text := firstNonEmpty(body.Input, body.Text)
	if strings.TrimSpace(text) == "" {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": "input is required"}), nil
	}
	c, err := resolveCredential(body.Credential, callbackID, sender)
	if err != nil {
		return mediaError(err), nil
	}
	a, err := adaptorForCredential(c)
	if err != nil {
		return mediaError(err), nil
	}
	meta := describeAdaptor(a)
	model := firstNonEmpty(body.Model, c.SpeechModel, meta.DefaultTTSModel, getConfig().SpeechModel)
	voice := firstNonEmpty(body.ReferenceID, body.Voice, c.DefaultVoice, meta.DefaultVoice, "alloy")
	plan, err := buildSpeechPlan(a, c, mustJSON(map[string]any{
		"model":           model,
		"input":           text,
		"voice":           voice,
		"language":        body.Language,
		"response_format": body.ResponseFormat,
		"speed":           speedValue(body.Speed),
	}), model)
	if err != nil {
		return mediaError(err), nil
	}
	headers := adaptorHeaders(a, c)
	headers.Set("Content-Type", firstNonEmpty(plan.ContentType, "application/json"))
	for k, v := range plan.Headers {
		headers.Set(k, v)
	}
	resp, err := sender.Do(pluginapi.HTTPRequest{
		Method: http.MethodPost, URL: c.apiBase() + plan.Path,
		Headers: headers, Body: plan.Body,
	})
	if err != nil {
		return managementJSON(http.StatusBadGateway, map[string]any{"error": "upstream transport failed"}), nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return mediaError(a.MapError(resp.StatusCode, resp.Body)), nil
	}
	audioBody, contentType, err := normalizeSpeech(a, resp.Body, resp.Headers.Get("Content-Type"))
	if err != nil {
		return mediaError(err), nil
	}
	if contentType == "" {
		contentType = audioMIMEForFormat(body.ResponseFormat)
	}
	return pluginapi.ManagementResponse{
		StatusCode: http.StatusOK,
		Headers:    http.Header{"Content-Type": {contentType}},
		Body:       audioBody,
	}, nil
}

func audioMIMEForFormat(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "wav":
		return "audio/wav"
	case "opus", "ogg":
		return "audio/ogg"
	case "flac":
		return "audio/flac"
	case "aac":
		return "audio/aac"
	case "pcm", "raw":
		return "audio/pcm"
	default:
		return "audio/mpeg"
	}
}

// handleMediaTranscriptions forwards one multipart transcription upload through
// the selected credential's adaptor and returns OpenAI-shaped JSON.
func handleMediaTranscriptions(req pluginapi.ManagementRequest, callbackID string, sender httpSender) (pluginapi.ManagementResponse, error) {
	contentType := req.Headers.Get("Content-Type")
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(contentType)), "multipart/") {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": "transcriptions need a multipart upload"}), nil
	}
	model, selector := transcriptionFields(req.Body, contentType)
	c, err := resolveCredential(selector, callbackID, sender)
	if err != nil {
		return mediaError(err), nil
	}
	a, err := adaptorForCredential(c)
	if err != nil {
		return mediaError(err), nil
	}
	meta := describeAdaptor(a)
	if model == "" {
		model = firstNonEmpty(c.STTModel, meta.DefaultSTTModel, getConfig().STTModel)
	}
	if execSTT, ok := a.(TranscriptionExecutor); ok {
		outBody, err := execSTT.ExecuteTranscription(c, req.Body, contentType, model, sender)
		if err != nil {
			return mediaError(err), nil
		}
		return pluginapi.ManagementResponse{
			StatusCode: http.StatusOK,
			Headers:    http.Header{"Content-Type": {"application/json"}},
			Body:       outBody,
		}, nil
	}
	plan, err := buildTranscriptionPlan(a, c, req.Body, contentType, model)
	if err != nil {
		return mediaError(err), nil
	}
	headers := adaptorHeaders(a, c)
	if plan.ContentType != "" {
		headers.Set("Content-Type", plan.ContentType)
	}
	for k, v := range plan.Headers {
		headers.Set(k, v)
	}
	resp, err := sender.Do(pluginapi.HTTPRequest{
		Method: http.MethodPost, URL: c.apiBase() + plan.Path,
		Headers: headers, Body: plan.Body,
	})
	if err != nil {
		return managementJSON(http.StatusBadGateway, map[string]any{"error": "upstream transport failed"}), nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return mediaError(a.MapError(resp.StatusCode, resp.Body)), nil
	}
	return pluginapi.ManagementResponse{
		StatusCode: http.StatusOK,
		Headers:    http.Header{"Content-Type": {"application/json"}},
		Body:       normalizeTranscription(a, resp.Body),
	}, nil
}

// transcriptionFields reads the model and credential selectors from a
// multipart upload without consuming the file parts.
func transcriptionFields(payload []byte, contentType string) (model, selector string) {
	boundary := ""
	for _, part := range strings.Split(contentType, ";") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(strings.ToLower(part), "boundary=") {
			boundary = strings.Trim(strings.TrimSpace(part[len("boundary="):]), `"`)
		}
	}
	if boundary == "" {
		return "", ""
	}
	sections := bytes.Split(payload, []byte("--"+boundary))
	for _, section := range sections {
		headerEnd := bytes.Index(section, []byte("\r\n\r\n"))
		if headerEnd < 0 {
			continue
		}
		header := strings.ToLower(string(section[:headerEnd]))
		value := strings.TrimSpace(string(section[headerEnd+4:]))
		value = strings.TrimSuffix(value, "\r\n")
		value = strings.TrimSuffix(value, "--")
		value = strings.TrimSpace(value)
		if strings.Contains(header, `name="model"`) && model == "" {
			model = value
		}
		if strings.Contains(header, `name="credential"`) && selector == "" {
			selector = value
		}
	}
	return model, selector
}

// handleMediaImages runs one OpenAI /v1/images/generations call and returns
// the upstream JSON document.
func handleMediaImages(req pluginapi.ManagementRequest, callbackID string, sender httpSender) (pluginapi.ManagementResponse, error) {
	var probe struct {
		Credential string `json:"credential"`
		Prompt     string `json:"prompt"`
	}
	_ = json.Unmarshal(req.Body, &probe)
	var doc map[string]any
	if err := json.Unmarshal(req.Body, &doc); err != nil {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": "invalid JSON body"}), nil
	}
	if strings.TrimSpace(probe.Prompt) == "" {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": "prompt is required"}), nil
	}
	c, err := resolveCredential(probe.Credential, callbackID, sender)
	if err != nil {
		return mediaError(err), nil
	}
	delete(doc, "credential")
	if _, ok := doc["model"]; !ok {
		doc["model"] = getConfig().ImageModel
	}
	a, err := adaptorForCredential(c)
	if err != nil {
		return mediaError(err), nil
	}
	model, _ := doc["model"].(string)
	defaultPath, err := a.ImagePath(model, false)
	if err != nil {
		return mediaError(err), nil
	}
	path, err := resolveEndpoint(c, EndpointImages, defaultPath)
	if err != nil {
		return mediaError(err), nil
	}
	raw, _ := json.Marshal(doc)
	resp, err := sender.Do(pluginapi.HTTPRequest{
		Method: http.MethodPost, URL: c.apiBase() + path,
		Headers: jsonHeaders(a, c), Body: raw,
	})
	if err != nil {
		return managementJSON(http.StatusBadGateway, map[string]any{"error": "upstream transport failed"}), nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return mediaError(a.MapError(resp.StatusCode, resp.Body)), nil
	}
	return pluginapi.ManagementResponse{
		StatusCode: http.StatusOK,
		Headers:    http.Header{"Content-Type": {"application/json"}},
		Body:       bytes.Clone(resp.Body),
	}, nil
}

// mediaError renders an executor-style plugin error as a management JSON
// document, preserving the mapped status code.
func mediaError(err error) pluginapi.ManagementResponse {
	var detail *pluginabi.Error
	if errors.As(err, &detail) && detail != nil {
		status := detail.HTTPStatus
		if status < 100 || status > 599 {
			status = http.StatusBadGateway
		}
		return managementJSON(status, map[string]any{"error": detail.Message, "code": detail.Code})
	}
	return managementJSON(http.StatusBadGateway, map[string]any{"error": "upstream request failed"})
}

func mustJSON(payload any) []byte {
	raw, _ := json.Marshal(payload)
	return raw
}

func speedValue(speed *float64) any {
	if speed != nil && *speed > 0 {
		return *speed
	}
	return nil
}

func managementJSON(status int, payload any) pluginapi.ManagementResponse {
	raw, _ := json.Marshal(payload)
	return pluginapi.ManagementResponse{
		StatusCode: status,
		Headers:    http.Header{"Content-Type": {"application/json; charset=utf-8"}},
		Body:       raw,
	}
}
