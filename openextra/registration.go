package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

var pluginVersion = "0.3.0"

type rpcAuthStart struct {
	pluginapi.AuthLoginStartRequest
	CallbackID string `json:"host_callback_id"`
}

type rpcAuthPoll struct {
	pluginapi.AuthLoginPollRequest
	CallbackID string `json:"host_callback_id"`
}

type rpcAuthRefresh struct {
	pluginapi.AuthRefreshRequest
	CallbackID string `json:"host_callback_id"`
}

type rpcModel struct {
	pluginapi.AuthModelRequest
	CallbackID string `json:"host_callback_id"`
}

type rpcManagement struct {
	pluginapi.ManagementRequest
	CallbackID string `json:"host_callback_id"`
}

type rpcExecution struct {
	pluginapi.ExecutorRequest
	CallbackID string `json:"host_callback_id"`
	StreamID   string `json:"stream_id"`
}

type rpcHTTP struct {
	pluginapi.ExecutorHTTPRequest
	CallbackID string `json:"host_callback_id"`
}

func unmarshal(raw []byte, out any) error {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	if json.Unmarshal(raw, out) != nil {
		return pluginabi.NewError("invalid_request", "invalid plugin request", 400)
	}
	return nil
}

func registration() any {
	return map[string]any{
		"schema_version": pluginabi.SchemaVersion,
		"metadata": pluginapi.Metadata{
			Name:             pluginName,
			Version:          pluginVersion,
			Author:           "EGD-corp",
			GitHubRepository: "https://github.com/gavanduffy/cpa-provider",
			Logo:             "https://openai.com/favicon.ico",
			ConfigFields: []pluginapi.ConfigField{
				{Name: "api_base", Type: pluginapi.ConfigFieldTypeString, Default: "https://api.openai.com", Description: "Default API origin; each credential may override it with base_url."},
				{Name: "api_type", Type: pluginapi.ConfigFieldTypeString, Default: "openai", Description: "Default API family (openai, fish, breeze, elevenlabs, deepgram, cartesia, assemblyai, groq, gemini, xai, mistral, kokoro, siliconflow, deepinfra, together, azure); each credential may override it with api_type."},
				{Name: "organization", Type: pluginapi.ConfigFieldTypeString, Default: "", Description: "Optional OpenAI-Organization header sent upstream."},
				{Name: "project", Type: pluginapi.ConfigFieldTypeString, Default: "", Description: "Optional OpenAI-Project header sent upstream."},
				{Name: "speech_model", Type: pluginapi.ConfigFieldTypeString, Default: "tts-1", Description: "Upstream TTS model; CPA normalizes speech requests to xAI names so the real model comes from here."},
				{Name: "stt_model", Type: pluginapi.ConfigFieldTypeString, Default: "whisper-1", Description: "Default upstream transcription model when the caller names none."},
				{Name: "image_model", Type: pluginapi.ConfigFieldTypeString, Default: "gpt-image-1", Description: "Default upstream image model when the caller names none."},
				{Name: "claim_speech_models", Type: pluginapi.ConfigFieldTypeBoolean, Default: false, Description: "Register tts-1/tts-1-hd/gpt-4o-mini-tts/grok-tts so /v1/audio/speech routes here. Off by default to avoid diverting speech traffic from other providers."},
				{Name: "endpoints", Type: pluginapi.ConfigFieldTypeObject, Default: map[string]string{}, Description: "Upstream path overrides by logical name (chat, models, images, images_edits, speech, transcriptions, embeddings); credentials may override per account."},
				{Name: "max_concurrency", Type: pluginapi.ConfigFieldTypeInteger, Default: 3, Description: "Maximum simultaneous requests per credential."},
			},
		},
		"capabilities": map[string]any{
			"auth_provider":           true,
			"model_provider":          true,
			"executor":                true,
			"executor_model_scope":    "oauth",
			"executor_input_formats":  []string{"openai", "openai-image", "openai-speech"},
			"executor_output_formats": []string{"openai", "openai-image", "openai-speech"},
			"management_api":          true,
		},
	}
}

func handleMethod(method string, raw []byte) (any, error) {
	switch method {
	case "plugin.register", "plugin.reconfigure":
		var r struct {
			ConfigYAML []byte `json:"config_yaml"`
		}
		if err := unmarshal(raw, &r); err != nil {
			return nil, err
		}
		if err := configure(r.ConfigYAML); err != nil {
			return nil, pluginabi.NewError("invalid_config", err.Error(), 400)
		}
		return registration(), nil
	case "plugin.quiesce", "plugin.shutdown":
		return map[string]any{}, nil
	case "auth.identifier":
		return map[string]any{
			"identifier":           providerID,
			"credential_providers": []string{providerID},
		}, nil
	case "executor.identifier":
		return map[string]string{"identifier": providerID}, nil
	case "auth.parse":
		var r pluginapi.AuthParseRequest
		if err := unmarshal(raw, &r); err != nil {
			return nil, err
		}
		return parseAuth(r)
	case "auth.login.start":
		var r rpcAuthStart
		if err := unmarshal(raw, &r); err != nil {
			return nil, err
		}
		v, err := startLogin(r.AuthLoginStartRequest)
		if err != nil {
			return nil, pluginabi.NewError("auth_error", err.Error(), 502)
		}
		return v, nil
	case "auth.login.poll":
		var r rpcAuthPoll
		if err := unmarshal(raw, &r); err != nil {
			return nil, err
		}
		v, err := pollLogin(r.AuthLoginPollRequest)
		if err != nil {
			return nil, pluginabi.NewError("auth_error", err.Error(), 400)
		}
		return v, nil
	case "auth.refresh":
		var r rpcAuthRefresh
		if err := unmarshal(raw, &r); err != nil {
			return nil, err
		}
		return refreshAuth(r.AuthRefreshRequest)
	case "management.register":
		return map[string]any{
			"routes": managementRoutes(),
			"resources": []map[string]any{
				{"path": "/studio", "menu": "OpenExtra Studio", "description": "Configure TTS/STT providers (Fish, Breeze, ElevenLabs, Deepgram, Cartesia, Groq, Kokoro, ...), manage accounts, adapt endpoints, and test speech, transcription, Codex/Grok voice & media."},
				{"path": "/studio.css", "menu": "", "description": "OpenExtra Studio stylesheet."},
				{"path": "/app.mjs", "menu": "", "description": "OpenExtra Studio web application."},
				{"path": "/realtime.mjs", "menu": "", "description": "OpenExtra Studio realtime WebSocket voice engine."},
				{"path": "/logo.svg", "menu": "", "description": "OpenExtra plugin mark."},
				{"path": "/icon.svg", "menu": "", "description": "Compact OpenExtra plugin mark."},
			},
		}, nil
	case "management.handle":
		var r rpcManagement
		if err := unmarshal(raw, &r); err != nil {
			return nil, err
		}
		sender := cpaSender{callbackID: r.CallbackID}
		reqPath := strings.TrimPrefix(r.Path, "/v0/management")
		switch reqPath {
		case accountsPath:
			return handleAccounts(r.ManagementRequest, r.CallbackID)
		case providersPath:
			return handleProviders(r.ManagementRequest)
		case configPath:
			return handleConfig(r.ManagementRequest)
		case testPath:
			return handleTestConnection(r.ManagementRequest, r.CallbackID, sender)
		case speechPath, transcriptionsPath, imagesPath:
			return handleMedia(r.ManagementRequest, r.CallbackID, sender)
		}
		return handleManagementResource(r.ManagementRequest)
	case "model.static":
		return staticModels(), nil
	case "model.for_auth":
		var r rpcModel
		if err := unmarshal(raw, &r); err != nil {
			return nil, err
		}
		v, err := modelsForAuth(r.AuthModelRequest, cpaSender{callbackID: r.CallbackID})
		if err != nil {
			return nil, pluginabi.NewError("model_error", err.Error(), 502)
		}
		return v, nil
	case "executor.execute":
		var r rpcExecution
		if err := unmarshal(raw, &r); err != nil {
			return nil, err
		}
		return execute(r.ExecutorRequest, cpaSender{callbackID: r.CallbackID})
	case "executor.execute_stream":
		var r rpcExecution
		if err := unmarshal(raw, &r); err != nil {
			return nil, err
		}
		return executeStream(r.ExecutorRequest, r.CallbackID, r.StreamID, cpaSender{callbackID: r.CallbackID})
	case "executor.count_tokens":
		return nil, pluginabi.NewError("not_supported", "OpenExtra does not expose a token-count endpoint", http.StatusNotImplemented)
	case "executor.http_request":
		var r rpcHTTP
		if err := unmarshal(raw, &r); err != nil {
			return nil, err
		}
		return httpRequest(r.ExecutorHTTPRequest, cpaSender{callbackID: r.CallbackID})
	default:
		return nil, pluginabi.NewError("unknown_method", "unknown plugin method", http.StatusNotImplemented)
	}
}

// cpaSender executes upstream HTTP through the host's transport policy.
type httpSender interface {
	Do(pluginapi.HTTPRequest) (pluginapi.HTTPResponse, error)
}

type cpaSender struct{ callbackID string }

func (s cpaSender) Do(req pluginapi.HTTPRequest) (pluginapi.HTTPResponse, error) {
	var out pluginapi.HTTPResponse
	if err := hostRPC("host.http.do", map[string]any{"host_callback_id": s.callbackID, "request": req}, &out); err != nil {
		return out, errors.New("upstream transport failed")
	}
	return out, nil
}
