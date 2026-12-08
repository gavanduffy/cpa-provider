package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func executorRequestFor(model, format, payload string, storage []byte) pluginapi.ExecutorRequest {
	return pluginapi.ExecutorRequest{
		AuthID: "test", Model: model, Format: format,
		StorageJSON: storage, Payload: []byte(payload),
	}
}

func mistralCredentialJSON() []byte {
	return []byte(`{"type":"openextra","api_type":"mistral","api_key":"mk","base_url":"https://api.mistral.ai"}`)
}

func TestMistralAdaptorRegistered(t *testing.T) {
	a, err := adaptorFor("mistral")
	if err != nil {
		t.Fatalf("mistral adaptor missing: %v", err)
	}
	if a.DisplayName() == "" || a.ID() != "mistral" {
		t.Fatalf("bad identity: %v", a)
	}
}

func TestMistralClassification(t *testing.T) {
	a, _ := adaptorFor("mistral")
	cases := map[string]string{
		"mistral-large-latest":    modelTypeChat,
		"magistral-medium-latest":  modelTypeChat,
		"codestral-latest":         modelTypeChat,
		"mistral-embed":            modelTypeChat,
		"voxtral-small-latest":     modelTypeAudio,
		"voxtral-mini-latest":      modelTypeAudio,
		"mistral/mistral-tts-voice": modelTypeAudio,
	}
	for id, want := range cases {
		if got := a.ClassifyModel(id); got != want {
			t.Fatalf("ClassifyModel(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestMistralImagesUnsupported(t *testing.T) {
	a, _ := adaptorFor("mistral")
	if _, err := a.ImagePath("voxtral-small-latest", false); err == nil {
		t.Fatal("mistral images must be unsupported")
	} else {
		var detail *pluginabi.Error
		if !errors.As(err, &detail) || detail.Code != "not_supported" {
			t.Fatalf("wrong error: %v", err)
		}
	}
	if _, _, err := a.PrepareImage([]byte(`{}`), "x", "application/json", false); err == nil {
		t.Fatal("mistral image prepare must be unsupported")
	}
}

func TestMistralSpeechUsesOpenAIShape(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	a, _ := adaptorFor("mistral")
	path, err := a.SpeechPath("mistral-tts")
	if err != nil || path != "/v1/audio/speech" {
		t.Fatalf("speech path = %q, %v", path, err)
	}
	raw, err := a.PrepareSpeech([]byte(`{"text":"bonjour","voice_id":"eve"}`), "mistral-tts")
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	if !strings.Contains(body, `"voice":"nova"`) || !strings.Contains(body, `"model":"mistral-tts"`) {
		t.Fatalf("speech reshape wrong: %s", body)
	}
	path, err = a.TranscriptionsPath("voxtral-small-latest")
	if err != nil || path != "/v1/audio/transcriptions" {
		t.Fatalf("transcriptions path = %q, %v", path, err)
	}
}

func TestMistralFallbackSeeds(t *testing.T) {
	a, _ := adaptorFor("mistral")
	byID := map[string]string{}
	for _, s := range a.FallbackSeeds() {
		byID[s.ID] = s.Type
	}
	if byID["voxtral-small-latest"] != modelTypeAudio {
		t.Fatalf("voxtral must seed as audio: %v", byID)
	}
	if byID["mistral-large-latest"] != modelTypeChat {
		t.Fatalf("mistral-large must seed as chat: %v", byID)
	}
	// Speech names stay claim-gated exactly like the OpenAI family.
	if len(a.ClaimableSpeechSeeds()) == 0 {
		t.Fatal("mistral must expose claimable speech names for CPA's speech route")
	}
}

func TestPrepareMistralChatAndSpeech(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	plan, err := prepareRequest(executorRequestFor("mistral-large-latest", "", `{"messages":[]}`, mistralCredentialJSON()), false)
	if err != nil {
		t.Fatalf("prepareRequest: %v", err)
	}
	if plan.HTTP.URL != "https://api.mistral.ai/v1/chat/completions" {
		t.Fatalf("URL = %q", plan.HTTP.URL)
	}
	if got := plan.HTTP.Headers.Get("Authorization"); got != "Bearer mk" {
		t.Fatalf("mistral uses bearer auth, got %q", got)
	}
	_, err = prepareRequest(executorRequestFor("grok-tts", "openai-image", `{"prompt":"x"}`, mistralCredentialJSON()), false)
	if err == nil {
		t.Fatal("mistral images must fail in prepareRequest")
	}
}

func TestResolveEndpointPrecedence(t *testing.T) {
	if err := configure([]byte("endpoints:\n  chat: /v1/config-chat\n")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	c := credential{APIKey: "k", APIType: "openai", BaseURL: "https://example.com"}
	got, err := resolveEndpoint(c, EndpointChat, "/v1/chat/completions")
	if err != nil || got != "/v1/config-chat" {
		t.Fatalf("config override lost: %q %v", got, err)
	}
	c.Endpoints = map[string]string{"chat": "/v1/cred-chat"}
	got, err = resolveEndpoint(c, EndpointChat, "/v1/chat/completions")
	if err != nil || got != "/v1/cred-chat" {
		t.Fatalf("credential override must win: %q %v", got, err)
	}
	got, err = resolveEndpoint(c, EndpointModels, "/v1/models")
	if err != nil || got != "/v1/models" {
		t.Fatalf("default must survive: %q %v", got, err)
	}
	c.Endpoints["chat"] = "not-a-path"
	if _, err := resolveEndpoint(c, EndpointChat, "/v1/chat/completions"); err == nil {
		t.Fatal("bad override must fail")
	}
}

func TestPrepareRequestUsesEndpointOverride(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	cred := []byte(`{"type":"openextra","api_key":"k","base_url":"https://proxy.example","endpoints":{"chat":"/openai/deployments/x/chat/completions"}}`)
	plan, err := prepareRequest(executorRequestFor("whatever", "", `{"messages":[]}`, cred), false)
	if err != nil {
		t.Fatalf("prepareRequest: %v", err)
	}
	if plan.HTTP.URL != "https://proxy.example/openai/deployments/x/chat/completions" {
		t.Fatalf("override not applied: %q", plan.HTTP.URL)
	}
}

func TestHTTPAllowlistAcceptsOverrides(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	a := openAIAdaptor{}
	c := credential{APIKey: "k", Endpoints: map[string]string{"chat": "/custom/chat"}}
	if !httpAllowlist(a, c, "/custom/chat") {
		t.Fatal("configured override path must be allowlisted")
	}
	if httpAllowlist(a, c, "/custom/other") {
		t.Fatal("unlisted path must stay blocked")
	}
}
