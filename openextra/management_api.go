package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
	"gopkg.in/yaml.v3"
)

// providerDisplayOrder gives the Web UI a curated order with dedicated TTS/STT
// providers front and center.
var providerDisplayOrder = map[string]int{
	"fish":        1,
	"breeze":      2,
	"elevenlabs":  3,
	"deepgram":    4,
	"cartesia":    5,
	"assemblyai":  6,
	"groq":        7,
	"gemini":      8,
	"xai":         9,
	"openai":      10,
	"mistral":     11,
	"kokoro":      12,
	"siliconflow": 13,
	"deepinfra":   14,
	"together":    15,
	"azure":       16,
}

func handleProviders(req pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
	if req.Method != http.MethodGet {
		return managementJSON(http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"}), nil
	}
	metas := allProviderMetas()
	sort.SliceStable(metas, func(i, j int) bool {
		oi, oki := providerDisplayOrder[metas[i].ID]
		oj, okj := providerDisplayOrder[metas[j].ID]
		if oki && okj && oi != oj {
			return oi < oj
		}
		if oki != okj {
			return oki
		}
		return metas[i].ID < metas[j].ID
	})
	ttsCount, sttCount := 0, 0
	for _, m := range metas {
		ttsCount += len(m.TTSModels)
		sttCount += len(m.STTModels)
	}
	return managementJSON(http.StatusOK, map[string]any{
		"plugin":          pluginID,
		"version":         pluginVersion,
		"providers":       metas,
		"provider_count":  len(metas),
		"tts_model_count": ttsCount,
		"stt_model_count": sttCount,
		"endpoint_keys": []string{
			EndpointSpeech, EndpointTranscriptions, EndpointChat, EndpointModels,
			EndpointImages, EndpointImagesEdits, EndpointCompletions, EndpointEmbeddings,
		},
	}), nil
}

type configView struct {
	APIBase           string            `json:"api_base"`
	APIType           string            `json:"api_type"`
	Organization      string            `json:"organization"`
	Project           string            `json:"project"`
	SpeechModel       string            `json:"speech_model"`
	STTModel          string            `json:"stt_model"`
	ImageModel        string            `json:"image_model"`
	ClaimSpeechModels bool              `json:"claim_speech_models"`
	Endpoints         map[string]string `json:"endpoints"`
	MaxConcurrency    int               `json:"max_concurrency"`
}

func toConfigView(c config) configView {
	ep := map[string]string{}
	for k, v := range c.Endpoints {
		ep[k] = v
	}
	return configView{
		APIBase:           c.APIBase,
		APIType:           c.APIType,
		Organization:      c.Organization,
		Project:           c.Project,
		SpeechModel:       c.SpeechModel,
		STTModel:          c.STTModel,
		ImageModel:        c.ImageModel,
		ClaimSpeechModels: c.ClaimSpeechModels,
		Endpoints:         ep,
		MaxConcurrency:    c.MaxConcurrency,
	}
}

func configYAMLSnippet(c config) string {
	type pluginBlock struct {
		Enabled bool   `yaml:"enabled"`
		Config  config `yaml:",inline"`
	}
	snippet := map[string]any{
		"plugins": map[string]any{
			"enabled": true,
			"configs": map[string]any{
				pluginID: pluginBlock{Enabled: true, Config: c},
			},
		},
	}
	raw, err := yaml.Marshal(snippet)
	if err != nil {
		return ""
	}
	return string(raw)
}

func handleConfig(req pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
	if req.Method == http.MethodGet {
		c := getConfig()
		return managementJSON(http.StatusOK, map[string]any{
			"config":              toConfigView(c),
			"yaml":                configYAMLSnippet(c),
			"supported_api_types": supportedAdaptors(),
		}), nil
	}
	if req.Method != http.MethodPost {
		return managementJSON(http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"}), nil
	}
	var patch struct {
		APIBase           *string           `json:"api_base"`
		APIType           *string           `json:"api_type"`
		Organization      *string           `json:"organization"`
		Project           *string           `json:"project"`
		SpeechModel       *string           `json:"speech_model"`
		STTModel          *string           `json:"stt_model"`
		ImageModel        *string           `json:"image_model"`
		ClaimSpeechModels *bool             `json:"claim_speech_models"`
		Endpoints         map[string]string `json:"endpoints"`
		MaxConcurrency    *int              `json:"max_concurrency"`
	}
	if len(req.Body) > 32<<10 || json.Unmarshal(req.Body, &patch) != nil {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": "invalid JSON configuration body"}), nil
	}
	next := getConfig()
	if patch.APIType != nil {
		next.APIType = strings.ToLower(strings.TrimSpace(*patch.APIType))
	}
	if patch.APIBase != nil {
		next.APIBase = strings.TrimSpace(*patch.APIBase)
	}
	if patch.Organization != nil {
		next.Organization = strings.TrimSpace(*patch.Organization)
	}
	if patch.Project != nil {
		next.Project = strings.TrimSpace(*patch.Project)
	}
	if patch.SpeechModel != nil {
		next.SpeechModel = strings.TrimSpace(*patch.SpeechModel)
	}
	if patch.STTModel != nil {
		next.STTModel = strings.TrimSpace(*patch.STTModel)
	}
	if patch.ImageModel != nil {
		next.ImageModel = strings.TrimSpace(*patch.ImageModel)
	}
	if patch.ClaimSpeechModels != nil {
		next.ClaimSpeechModels = *patch.ClaimSpeechModels
	}
	if patch.MaxConcurrency != nil {
		next.MaxConcurrency = *patch.MaxConcurrency
	}
	if patch.Endpoints != nil {
		cleaned := map[string]string{}
		for k, v := range patch.Endpoints {
			k = strings.ToLower(strings.TrimSpace(k))
			v = strings.TrimSpace(v)
			if k == "" || v == "" {
				continue
			}
			if err := validateEndpointPath(k, v); err != nil {
				return managementJSON(http.StatusBadRequest, map[string]any{"error": err.Error()}), nil
			}
			cleaned[k] = v
		}
		next.Endpoints = cleaned
	}
	encoded, err := yaml.Marshal(next)
	if err != nil {
		return managementJSON(http.StatusInternalServerError, map[string]any{"error": "failed to encode configuration"}), nil
	}
	if err := configure(encoded); err != nil {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": err.Error()}), nil
	}
	applied := getConfig()
	return managementJSON(http.StatusOK, map[string]any{
		"ok":                  true,
		"config":              toConfigView(applied),
		"yaml":                configYAMLSnippet(applied),
		"supported_api_types": supportedAdaptors(),
		"message":             "Configuration applied live in memory. Copy the YAML snippet into config.yaml to persist across restarts.",
	}), nil
}

func handleTestConnection(req pluginapi.ManagementRequest, callbackID string, sender httpSender) (pluginapi.ManagementResponse, error) {
	if req.Method == http.MethodGet {
		return managementJSON(http.StatusOK, map[string]any{
			"usage": `POST {"credential":"..."} or {"api_type":"fish","api_key":"...","base_url":"..."} to test connectivity`,
		}), nil
	}
	if req.Method != http.MethodPost {
		return managementJSON(http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"}), nil
	}
	var body struct {
		Credential   string            `json:"credential"`
		APIType      string            `json:"api_type"`
		APIKey       string            `json:"api_key"`
		BaseURL      string            `json:"base_url"`
		Organization string            `json:"organization"`
		Project      string            `json:"project"`
		Endpoints    map[string]string `json:"endpoints"`
	}
	if len(req.Body) > 32<<10 || json.Unmarshal(req.Body, &body) != nil {
		return managementJSON(http.StatusBadRequest, map[string]any{"error": "invalid JSON body"}), nil
	}
	var c credential
	var err error
	if strings.TrimSpace(body.Credential) != "" && strings.TrimSpace(body.APIKey) == "" {
		c, err = resolveCredential(body.Credential, callbackID, sender)
		if err != nil {
			return mediaError(err), nil
		}
	} else {
		apiType := firstNonEmpty(strings.ToLower(strings.TrimSpace(body.APIType)), getConfig().APIType)
		if _, err := adaptorFor(apiType); err != nil {
			return managementJSON(http.StatusBadRequest, map[string]any{"error": err.Error()}), nil
		}
		key := strings.TrimSpace(body.APIKey)
		if key == "" && adaptorAllowsEmptyKey(apiType) {
			key = "local"
		}
		if key == "" {
			return managementJSON(http.StatusBadRequest, map[string]any{"error": "api_key or credential is required"}), nil
		}
		base := strings.TrimRight(firstNonEmpty(body.BaseURL, defaultBaseURLFor(apiType)), "/")
		c = credential{
			Type:         providerID,
			APIKey:       key,
			APIType:      apiType,
			BaseURL:      base,
			Organization: strings.TrimSpace(body.Organization),
			Project:      strings.TrimSpace(body.Project),
			Endpoints:    body.Endpoints,
		}
	}
	a, err := adaptorForCredential(c)
	if err != nil {
		return mediaError(err), nil
	}
	probePath := a.ModelsPath()
	if probePath != "" {
		probePath, err = resolveEndpoint(c, EndpointModels, probePath)
		if err != nil {
			return mediaError(err), nil
		}
	}
	// Providers without /v1/models: probe a safe read-only endpoint.
	if probePath == "" {
		switch a.ID() {
		case "breeze":
			probePath = "/v1/voices"
		case "cartesia":
			probePath = "/voices"
		case "fish":
			probePath = "/model?page_size=1"
		case "deepgram":
			probePath = "/v1/projects"
		case "assemblyai":
			probePath = "/v2/transcript?limit=1"
		default:
			probePath = "/v1/models"
		}
	}
	start := time.Now()
	resp, err := sender.Do(pluginapi.HTTPRequest{
		Method:  http.MethodGet,
		URL:     c.apiBase() + probePath,
		Headers: adaptorHeaders(a, c),
	})
	latencyMs := time.Since(start).Milliseconds()
	if err != nil {
		return managementJSON(http.StatusOK, map[string]any{
			"ok":         false,
			"provider":   a.ID(),
			"base_url":   c.apiBase(),
			"probe_path": probePath,
			"latency_ms": latencyMs,
			"message":    "Could not reach upstream host: " + err.Error(),
		}), nil
	}
	modelsFound, sample := extractProbeModels(resp.Body)
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	msg := fmt.Sprintf("HTTP %d from %s%s (%d ms)", resp.StatusCode, c.apiBase(), probePath, latencyMs)
	if ok && modelsFound > 0 {
		msg = fmt.Sprintf("Connected! Discovered %d models/voices in %d ms.", modelsFound, latencyMs)
	} else if ok {
		msg = fmt.Sprintf("Connected! Upstream responded HTTP %d in %d ms.", resp.StatusCode, latencyMs)
	} else if detail := upstreamMessage(resp.Body); detail != "" {
		msg = fmt.Sprintf("Upstream rejected probe (HTTP %d): %s", resp.StatusCode, detail)
	}
	return managementJSON(http.StatusOK, map[string]any{
		"ok":            ok,
		"status_code":   resp.StatusCode,
		"provider":      a.ID(),
		"base_url":      c.apiBase(),
		"probe_path":    probePath,
		"latency_ms":    latencyMs,
		"models_found":  modelsFound,
		"sample_models": sample,
		"message":       msg,
	}), nil
}

func extractProbeModels(body []byte) (int, []string) {
	var dataList struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Items []struct {
			ID    string `json:"_id"`
			Title string `json:"title"`
		} `json:"items"`
		Voices []struct {
			VoiceID string `json:"voice_id"`
			ID      string `json:"id"`
			Name    string `json:"name"`
		} `json:"voices"`
	}
	if json.Unmarshal(body, &dataList) == nil {
		var ids []string
		for _, d := range dataList.Data {
			if d.ID != "" {
				ids = append(ids, d.ID)
			}
		}
		for _, it := range dataList.Items {
			if label := firstNonEmpty(it.Title, it.ID); label != "" {
				ids = append(ids, label)
			}
		}
		for _, v := range dataList.Voices {
			if label := firstNonEmpty(v.Name, v.VoiceID, v.ID); label != "" {
				ids = append(ids, label)
			}
		}
		if len(ids) > 0 {
			limit := len(ids)
			if limit > 12 {
				limit = 12
			}
			return len(ids), ids[:limit]
		}
	}
	// Some providers (e.g. ElevenLabs /v1/models, Cartesia /voices) return a top-level JSON array.
	var arr []struct {
		ID      string `json:"id"`
		ModelID string `json:"model_id"`
		Name    string `json:"name"`
	}
	if json.Unmarshal(body, &arr) == nil && len(arr) > 0 {
		ids := make([]string, 0, len(arr))
		for _, item := range arr {
			if label := firstNonEmpty(item.ModelID, item.Name, item.ID); label != "" {
				ids = append(ids, label)
			}
		}
		limit := len(ids)
		if limit > 12 {
			limit = 12
		}
		return len(ids), ids[:limit]
	}
	return 0, nil
}
