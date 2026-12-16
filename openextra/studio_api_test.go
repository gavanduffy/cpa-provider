package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestManagementRegisterIncludesStudioMenu(t *testing.T) {
	out, err := handleMethod("management.register", nil)
	if err != nil {
		t.Fatal(err)
	}
	doc, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("unexpected management.register response: %#v", out)
	}
	resources, ok := doc["resources"].([]map[string]any)
	if !ok {
		t.Fatalf("resources missing: %#v", doc)
	}
	foundMenu := false
	for _, r := range resources {
		if r["path"] == "/studio" && r["menu"] == "OpenExtra Studio" {
			foundMenu = true
		}
	}
	if !foundMenu {
		t.Fatalf("OpenExtra Studio menu resource missing: %#v", resources)
	}
}

func TestManagementStudioResourcesServed(t *testing.T) {
	cases := map[string]string{
		resourcePrefix + "/studio":       "text/html",
		resourcePrefix + "/studio.css":   "text/css",
		resourcePrefix + "/app.mjs":      "text/javascript",
		resourcePrefix + "/realtime.mjs": "text/javascript",
		resourcePrefix + "/logo.svg":     "image/svg+xml",
		resourcePrefix + "/icon.svg":     "image/svg+xml",
	}
	for path, wantMIME := range cases {
		resp, err := handleManagementResource(pluginapi.ManagementRequest{Method: http.MethodGet, Path: path})
		if err != nil {
			t.Fatalf("resource %s error: %v", path, err)
		}
		if resp.StatusCode != http.StatusOK || len(resp.Body) == 0 {
			t.Fatalf("resource %s status=%d len=%d", path, resp.StatusCode, len(resp.Body))
		}
		if !strings.Contains(resp.Headers.Get("Content-Type"), wantMIME) {
			t.Fatalf("resource %s content-type=%q, want %q", path, resp.Headers.Get("Content-Type"), wantMIME)
		}
	}
}

func TestManagementProvidersEndpointAndPrefixNormalization(t *testing.T) {
	// Test through handleMethod using the real host-prefixed /v0/management path.
	reqRaw, _ := json.Marshal(rpcManagement{
		ManagementRequest: pluginapi.ManagementRequest{
			Method: http.MethodGet,
			Path:   "/v0/management" + providersPath,
		},
	})
	out, err := handleMethod("management.handle", reqRaw)
	if err != nil {
		t.Fatal(err)
	}
	resp, ok := out.(pluginapi.ManagementResponse)
	if !ok || resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected providers response: %#v", out)
	}
	var payload struct {
		Providers     []ProviderMeta `json:"providers"`
		ProviderCount int            `json:"provider_count"`
		TTSModelCount int            `json:"tts_model_count"`
		STTModelCount int            `json:"stt_model_count"`
	}
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.ProviderCount < 14 || payload.TTSModelCount < 30 || payload.STTModelCount < 15 {
		t.Fatalf("expected rich provider catalog, got providers=%d tts=%d stt=%d",
			payload.ProviderCount, payload.TTSModelCount, payload.STTModelCount)
	}
}

func TestManagementConfigLiveUpdateAndYAML(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })

	resp, err := handleConfig(pluginapi.ManagementRequest{
		Method: http.MethodPost,
		Path:   configPath,
		Body:   []byte(`{"api_type":"fish","api_base":"https://api.fish.audio","speech_model":"s3-pro","stt_model":"transcribe-2-pro","claim_speech_models":true,"max_concurrency":6}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("config update failed: %d %s", resp.StatusCode, resp.Body)
	}
	c := getConfig()
	if c.APIType != "fish" || c.SpeechModel != "s3-pro" || !c.ClaimSpeechModels || c.MaxConcurrency != 6 {
		t.Fatalf("live config not applied: %+v", c)
	}
	if !strings.Contains(string(resp.Body), "claim_speech_models: true") {
		t.Fatalf("YAML snippet missing expected fields: %s", resp.Body)
	}
}

func TestManagementTestConnectionProbe(t *testing.T) {
	sender := &stubSender{resp: okJSON(`{"data":[{"id":"whisper-large-v3-turbo"},{"id":"playai-tts"}]}`)}
	resp, err := handleTestConnection(pluginapi.ManagementRequest{
		Method: http.MethodPost,
		Path:   testPath,
		Body:   []byte(`{"api_type":"groq","api_key":"gsk_test"}`),
	}, "", sender)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("test endpoint failed: %d %s", resp.StatusCode, resp.Body)
	}
	if sender.last.URL != "https://api.groq.com/openai/v1/models" {
		t.Fatalf("probe URL = %q", sender.last.URL)
	}
	var out map[string]any
	if err := json.Unmarshal(resp.Body, &out); err != nil || out["ok"] != true {
		t.Fatalf("expected ok=true, got %s", resp.Body)
	}
}
