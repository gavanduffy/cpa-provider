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

const accountsPath = "/plugins/" + pluginID + "/accounts"

const speechPath = "/plugins/" + pluginID + "/audio/speech"
const transcriptionsPath = "/plugins/" + pluginID + "/audio/transcriptions"
const imagesPath = "/plugins/" + pluginID + "/images/generations"

// maxManagementMediaBytes caps direct media uploads through the management
// API (OpenAI allows 25 MB audio files; the extra headroom covers framing).
const maxManagementMediaBytes = 26 << 20

func managementRoutes() []map[string]string {
	paths := []string{accountsPath, speechPath, transcriptionsPath, imagesPath}
	routes := make([]map[string]string, 0, len(paths)*2)
	for _, path := range paths {
		routes = append(routes, map[string]string{"method": http.MethodGet, "path": path})
		routes = append(routes, map[string]string{"method": http.MethodPost, "path": path})
	}
	return routes
}

// handleAccounts imports an API key without any browser flow, for CPA hosts
// that cannot open a browser. base_url selects the OpenAI-compatible
// upstream this key talks to.
func handleAccounts(req pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
	if req.Method == http.MethodGet {
		return managementJSON(http.StatusOK, map[string]any{
			"provider": providerID,
			"import":   `POST {"api_key":"...","base_url":"https://api.openai.com"} to this path`,
		}), nil
	}
	if req.Method != http.MethodPost {
		return managementJSON(http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"}), nil
	}
	var body struct {
		APIKey       string            `json:"api_key"`
		APIType      string            `json:"api_type"`
		BaseURL      string            `json:"base_url"`
		Organization string            `json:"organization"`
		Project      string            `json:"project"`
		Label        string            `json:"label"`
		Endpoints    map[string]string `json:"endpoints"`
	}
	if len(req.Body) > 16<<10 || json.Unmarshal(req.Body, &body) != nil {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": "invalid JSON body"}), nil
	}
	key := strings.TrimSpace(body.APIKey)
	if key == "" || strings.ContainsAny(key, "\r\n\t ") {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": "api_key is required"}), nil
	}
	apiType := strings.ToLower(strings.TrimSpace(body.APIType))
	if apiType == "" {
		apiType = getConfig().APIType
	}
	if _, err := adaptorFor(apiType); err != nil {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": err.Error()}), nil
	}
	base := strings.TrimRight(strings.TrimSpace(body.BaseURL), "/")
	if base == "" {
		base = getConfig().APIBase
	}
	if !strings.HasPrefix(base, "https://") && !strings.HasPrefix(base, "http://") {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": "base_url must be an http(s) URL"}), nil
	}
	endpoints := map[string]string{}
	for key, value := range body.Endpoints {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || value == "" {
			continue
		}
		if err := validateEndpointPath(key, value); err != nil {
			return managementJSON(http.StatusBadRequest, map[string]any{"error": err.Error()}), nil
		}
		endpoints[key] = value
	}
	storage, _ := json.Marshal(credential{
		Type: providerID, APIKey: key, APIType: apiType, BaseURL: base,
		Organization: strings.TrimSpace(body.Organization), Project: strings.TrimSpace(body.Project),
		Label: strings.TrimSpace(body.Label), Endpoints: endpoints,
	})
	var saved pluginapi.HostAuthSaveResponse
	if err := hostRPC("host.auth.save", pluginapi.HostAuthSaveRequest{
		Name: pluginID + "-" + authID(key+"|"+base)[:12] + ".json",
		JSON: storage,
	}, &saved); err != nil {
		return managementJSON(http.StatusBadGateway, map[string]any{"error": "could not save the credential"}), nil
	}
	return managementJSON(http.StatusCreated, map[string]any{
		"file_name": saved.Name,
		"path":      saved.Path,
		"label":     firstNonEmpty(body.Label, base),
		"base_url":  base,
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
	switch req.Path {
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

// handleMediaSpeech runs one OpenAI /v1/audio/speech call and returns the
// audio bytes with the upstream content type.
func handleMediaSpeech(req pluginapi.ManagementRequest, callbackID string, sender httpSender) (pluginapi.ManagementResponse, error) {
	var body struct {
		Credential     string   `json:"credential"`
		Model          string   `json:"model"`
		Input          string   `json:"input"`
		Voice          string   `json:"voice"`
		ResponseFormat string   `json:"response_format"`
		Speed          *float64 `json:"speed"`
	}
	if json.Unmarshal(req.Body, &body) != nil {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": "invalid JSON body"}), nil
	}
	if strings.TrimSpace(body.Input) == "" {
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
	model := firstNonEmpty(body.Model, getConfig().SpeechModel)
	defaultPath, err := a.SpeechPath(model)
	if err != nil {
		return mediaError(err), nil
	}
	path, err := resolveEndpoint(c, EndpointSpeech, defaultPath)
	if err != nil {
		return mediaError(err), nil
	}
	prepared, err := a.PrepareSpeech(mustJSON(map[string]any{
		"model":           model,
		"input":           body.Input,
		"voice":           firstNonEmpty(body.Voice, "alloy"),
		"response_format": body.ResponseFormat,
		"speed":           speedValue(body.Speed),
	}), model)
	if err != nil {
		return mediaError(err), nil
	}
	resp, err := sender.Do(pluginapi.HTTPRequest{
		Method: http.MethodPost, URL: c.apiBase() + path,
		Headers: jsonHeaders(a, c), Body: prepared,
	})
	if err != nil {
		return managementJSON(http.StatusBadGateway, map[string]any{"error": "upstream transport failed"}), nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return mediaError(a.MapError(resp.StatusCode, resp.Body)), nil
	}
	contentType := resp.Headers.Get("Content-Type")
	if contentType == "" {
		contentType = "audio/mpeg"
	}
	return pluginapi.ManagementResponse{
		StatusCode: http.StatusOK,
		Headers:    http.Header{"Content-Type": {contentType}},
		Body:       bytes.Clone(resp.Body),
	}, nil
}

// handleMediaTranscriptions forwards one multipart transcription upload and
// returns the upstream JSON verdict.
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
	if model == "" {
		model = getConfig().STTModel
	}
	defaultPath, err := a.TranscriptionsPath(model)
	if err != nil {
		return mediaError(err), nil
	}
	path, err := resolveEndpoint(c, EndpointTranscriptions, defaultPath)
	if err != nil {
		return mediaError(err), nil
	}
	body, outType, err := restampMultipartModel(req.Body, model, contentType, nil)
	if err != nil {
		return mediaError(err), nil
	}
	headers := adaptorHeaders(a, c)
	headers.Set("Content-Type", outType)
	resp, err := sender.Do(pluginapi.HTTPRequest{
		Method: http.MethodPost, URL: c.apiBase() + path,
		Headers: headers, Body: body,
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
