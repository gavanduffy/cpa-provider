package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func parseAuth(req pluginapi.AuthParseRequest) (pluginapi.AuthParseResponse, error) {
	var raw credential
	if err := json.Unmarshal(req.RawJSON, &raw); err != nil {
		if req.Provider == providerID {
			return pluginapi.AuthParseResponse{}, errors.New("OpenExtra auth record has invalid JSON")
		}
		return pluginapi.AuthParseResponse{Handled: false}, nil
	}
	if req.Provider != "" && req.Provider != providerID {
		return pluginapi.AuthParseResponse{Handled: false}, nil
	}
	if raw.Type != "" && raw.Type != providerID && raw.Type != "openai-compatible" && raw.Type != "openai_compatible" {
		return pluginapi.AuthParseResponse{Handled: false}, nil
	}
	apiType := strings.ToLower(strings.TrimSpace(raw.APIType))
	if apiType == "" {
		apiType = getConfig().APIType
	}
	if _, err := adaptorFor(apiType); err != nil {
		return pluginapi.AuthParseResponse{}, err
	}
	key := strings.TrimSpace(raw.APIKey)
	if key == "" && adaptorAllowsEmptyKey(apiType) {
		key = "local"
	}
	if key == "" || strings.ContainsAny(key, "\r\n\t ") {
		return pluginapi.AuthParseResponse{}, errors.New("OpenExtra auth record has no usable API key")
	}
	base := strings.TrimRight(strings.TrimSpace(raw.BaseURL), "/")
	if base == "" {
		base = defaultBaseURLFor(apiType)
	}
	endpoints := map[string]string{}
	for key, value := range raw.Endpoints {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || value == "" {
			continue
		}
		if err := validateEndpointPath(key, value); err != nil {
			return pluginapi.AuthParseResponse{}, err
		}
		endpoints[strings.ToLower(key)] = value
	}
	normalized, _ := json.Marshal(credential{
		Type: providerID, APIKey: key, APIType: apiType, BaseURL: base,
		Organization: strings.TrimSpace(raw.Organization), Project: strings.TrimSpace(raw.Project),
		Label: strings.TrimSpace(raw.Label), SpeechModel: strings.TrimSpace(raw.SpeechModel),
		STTModel: strings.TrimSpace(raw.STTModel), DefaultVoice: strings.TrimSpace(raw.DefaultVoice),
		Endpoints: endpoints,
	})
	var metadata map[string]any
	_ = json.Unmarshal(normalized, &metadata)
	attributes := map[string]string{"api_key": key, "api_type": apiType, "base_url": base}
	if org := strings.TrimSpace(raw.Organization); org != "" {
		attributes["organization"] = org
	}
	if proj := strings.TrimSpace(raw.Project); proj != "" {
		attributes["project"] = proj
	}
	if sm := strings.TrimSpace(raw.SpeechModel); sm != "" {
		attributes["speech_model"] = sm
	}
	if stt := strings.TrimSpace(raw.STTModel); stt != "" {
		attributes["stt_model"] = stt
	}
	if dv := strings.TrimSpace(raw.DefaultVoice); dv != "" {
		attributes["default_voice"] = dv
	}
	auth := pluginapi.AuthData{
		Provider:    providerID,
		ID:          authID(key + "|" + base),
		FileName:    req.FileName,
		Label:       firstNonEmpty(raw.Label, base),
		StorageJSON: normalized,
		Metadata:    metadata,
		Attributes:  attributes,
	}
	return pluginapi.AuthParseResponse{Handled: true, Auth: auth}, nil
}

func refreshAuth(req pluginapi.AuthRefreshRequest) (pluginapi.AuthRefreshResponse, error) {
	c, err := readCredential(req.StorageJSON, req.Attributes)
	if err != nil {
		return pluginapi.AuthRefreshResponse{}, err
	}
	storage := req.StorageJSON
	if len(storage) == 0 {
		storage, _ = json.Marshal(credential{Type: providerID, APIKey: c.APIKey, BaseURL: c.apiBase(), Label: c.label()})
	}
	return pluginapi.AuthRefreshResponse{Auth: pluginapi.AuthData{
		Provider: req.AuthProvider, ID: req.AuthID, StorageJSON: storage,
		Metadata: req.Metadata, Attributes: map[string]string{"api_key": c.APIKey, "api_type": c.APIType, "base_url": c.apiBase()},
	}}, nil
}

// startLogin explains that generic OpenAI-compatible providers have no
// browser sign-in: credentials are imported as API keys.
func startLogin(req pluginapi.AuthLoginStartRequest) (pluginapi.AuthLoginStartResponse, error) {
	return pluginapi.AuthLoginStartResponse{}, errors.New("OpenExtra has no browser sign-in; import an API key with the management accounts endpoint or an auth file")
}

func pollLogin(req pluginapi.AuthLoginPollRequest) (pluginapi.AuthLoginPollResponse, error) {
	return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusError, Message: "OpenExtra has no browser sign-in"}, nil
}

func authID(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:8])
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

var _ = pluginabi.ABIVersion
