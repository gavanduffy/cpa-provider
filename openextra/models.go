package main

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

// modelTypeImage is the registry model type CPA's /v1/images/* endpoints
// require (registry.OpenAIImageModelType). Models registered with this type
// are routed to this plugin's executor with the image payload.
const modelTypeImage = "openai-image"

const modelTypeChat = "chat"

const modelTypeAudio = "audio"

type modelSeed struct {
	ID   string
	Name string
	Type string
}

func staticModels() pluginapi.ModelResponse {
	a, err := adaptorFor(getConfig().APIType)
	if err != nil {
		a = openAIAdaptor{}
	}
	seeds := append([]modelSeed(nil), a.FallbackSeeds()...)
	if getConfig().ClaimSpeechModels {
		seeds = append(seeds, a.ClaimableSpeechSeeds()...)
	}
	models := make([]pluginapi.ModelInfo, 0, len(seeds))
	for _, m := range seeds {
		models = append(models, modelInfo(m.ID, m.Name, m.Type))
	}
	return pluginapi.ModelResponse{Provider: providerID, Models: models}
}

func modelInfo(id, display, modelType string) pluginapi.ModelInfo {
	info := pluginapi.ModelInfo{
		ID:                         id,
		Object:                     "model",
		Created:                    time.Now().Unix(),
		OwnedBy:                    providerID,
		Type:                       modelType,
		DisplayName:                firstNonEmpty(display, id),
		Name:                       id,
		SupportedGenerationMethods: []string{"chat.completions"},
	}
	switch modelType {
	case modelTypeImage:
		info.SupportedGenerationMethods = []string{"images.generations", "images.edits"}
		info.SupportedInputModalities = []string{"text", "image"}
		info.SupportedOutputModalities = []string{"image"}
	case modelTypeAudio:
		info.SupportedGenerationMethods = []string{"audio.speech", "audio.transcriptions"}
		info.SupportedInputModalities = []string{"text", "audio"}
		info.SupportedOutputModalities = []string{"text", "audio"}
	default:
		info.SupportedInputModalities = []string{"text"}
		info.SupportedOutputModalities = []string{"text"}
	}
	return info
}

func modelsForAuth(req pluginapi.AuthModelRequest, sender httpSender) (pluginapi.ModelResponse, error) {
	c, err := readCredential(req.StorageJSON, req.Attributes)
	if err != nil {
		return pluginapi.ModelResponse{}, err
	}
	a, err := adaptorForCredential(c)
	if err != nil {
		return pluginapi.ModelResponse{}, err
	}
	modelsPath, err := resolveEndpoint(c, EndpointModels, a.ModelsPath())
	if err != nil {
		return pluginapi.ModelResponse{}, err
	}
	if strings.TrimSpace(modelsPath) == "" {
		return staticModels(), nil
	}
	resp, err := sender.Do(pluginapi.HTTPRequest{
		Method: http.MethodGet,
		URL:    c.apiBase() + modelsPath,
		Headers: adaptorHeaders(a, c),
	})
	if err != nil {
		return staticModels(), nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return staticModels(), nil
	}
	var listing struct {
		Data []struct {
			ID      string `json:"id"`
			OwnedBy string `json:"owned_by"`
		} `json:"data"`
	}
	if json.Unmarshal(resp.Body, &listing) != nil || listing.Data == nil {
		return staticModels(), nil
	}
	claimSpeech := getConfig().ClaimSpeechModels
	seen := map[string]bool{}
	models := make([]pluginapi.ModelInfo, 0, len(listing.Data))
	for _, item := range listing.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" || seen[id] {
			continue
		}
		if claimableSpeechIDs(a, id) && !claimSpeech {
			continue
		}
		seen[id] = true
		models = append(models, modelInfo(id, firstNonEmpty(item.OwnedBy, id), a.ClassifyModel(id)))
	}
	if len(models) == 0 {
		return staticModels(), nil
	}
	sort.SliceStable(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return pluginapi.ModelResponse{Provider: providerID, Models: models}, nil
}

// adaptorHeaders converts an adaptor's header map into an HTTP header with
// JSON accept semantics.
func adaptorHeaders(a Adaptor, c credential) http.Header {
	h := http.Header{
		"Accept": {"application/json"},
	}
	for key, value := range a.Headers(c) {
		h.Set(key, value)
	}
	return h
}
