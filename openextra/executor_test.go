package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

type stubSender struct {
	resp pluginapi.HTTPResponse
	err  error
	last pluginapi.HTTPRequest
}

func (s *stubSender) Do(req pluginapi.HTTPRequest) (pluginapi.HTTPResponse, error) {
	s.last = req
	return s.resp, s.err
}

func okJSON(body string) pluginapi.HTTPResponse {
	return pluginapi.HTTPResponse{
		StatusCode: 200,
		Headers:    map[string][]string{"Content-Type": {"application/json"}},
		Body:       []byte(body),
	}
}

func credentialJSON() []byte {
	return []byte(`{"type":"openextra","api_key":"test-key","base_url":"https://upstream.example"}`)
}

func TestPrepareChatRequest(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	plan, err := prepareRequest(pluginapi.ExecutorRequest{
		Model:       "openextra/gpt-4o-mini",
		StorageJSON: credentialJSON(),
		Payload:     []byte(`{"messages":[{"role":"user","content":"hello"}]}`),
	}, false)
	if err != nil {
		t.Fatalf("prepareRequest: %v", err)
	}
	if plan.HTTP.URL != "https://upstream.example/v1/chat/completions" {
		t.Fatalf("URL = %q", plan.HTTP.URL)
	}
	var body map[string]any
	if err := json.Unmarshal(plan.HTTP.Body, &body); err != nil {
		t.Fatal(err)
	}
	if body["model"] != "gpt-4o-mini" {
		t.Fatalf("model prefix not stripped: %v", body["model"])
	}
	if plan.HTTP.Headers.Get("Authorization") != "Bearer test-key" {
		t.Fatalf("auth header = %q", plan.HTTP.Headers.Get("Authorization"))
	}
}

func TestPrepareImageRequest(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	plan, err := prepareRequest(pluginapi.ExecutorRequest{
		Model:       "gpt-image-1",
		Format:      "openai-image",
		StorageJSON: credentialJSON(),
		Payload:     []byte(`{"prompt":"a cat","size":"1024x1024"}`),
	}, false)
	if err != nil {
		t.Fatalf("prepareRequest: %v", err)
	}
	if plan.HTTP.URL != "https://upstream.example/v1/images/generations" {
		t.Fatalf("URL = %q", plan.HTTP.URL)
	}
	if !strings.Contains(string(plan.HTTP.Body), `"model":"gpt-image-1"`) {
		t.Fatalf("model not stamped: %s", plan.HTTP.Body)
	}
}

func TestPrepareImageEditsRequest(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	plan, err := prepareRequest(pluginapi.ExecutorRequest{
		Model:       "openextra/gpt-image-1",
		Format:      "openai-image",
		StorageJSON: credentialJSON(),
		Payload:     []byte(`{"image":"b64...","prompt":"edit it","mask":"b64..."}`),
	}, false)
	if err != nil {
		t.Fatalf("prepareRequest: %v", err)
	}
	if plan.HTTP.URL != "https://upstream.example/v1/images/edits" {
		t.Fatalf("URL = %q", plan.HTTP.URL)
	}
}

func TestPrepareSpeechRequest(t *testing.T) {
	if err := configure([]byte("speech_model: tts-1-hd\n")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	plan, err := prepareRequest(pluginapi.ExecutorRequest{
		Model:       "grok-tts",
		Format:      "openai-speech",
		StorageJSON: credentialJSON(),
		Payload:     []byte(`{"text":"hello","voice_id":"nova","language":"en"}`),
	}, false)
	if err != nil {
		t.Fatalf("prepareRequest: %v", err)
	}
	if plan.HTTP.URL != "https://upstream.example/v1/audio/speech" {
		t.Fatalf("URL = %q", plan.HTTP.URL)
	}
	var body map[string]any
	if err := json.Unmarshal(plan.HTTP.Body, &body); err != nil {
		t.Fatal(err)
	}
	// The host mapped the client's "nova" onto Grok's "eve"; the forward
	// must map it back for the OpenAI-compatible upstream.
	if body["model"] != "tts-1-hd" || body["voice"] != "nova" || body["input"] != "hello" {
		t.Fatalf("speech reshape wrong: %v", body)
	}
	if _, ok := body["language"]; ok {
		t.Fatalf("xAI language must not leak upstream: %v", body)
	}
}

func TestExecuteSpeechReturnsAudio(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	sender := &stubSender{resp: pluginapi.HTTPResponse{
		StatusCode: 200,
		Headers:    map[string][]string{"Content-Type": {"audio/mpeg"}},
		Body:       []byte("fake-mp3"),
	}}
	out, err := execute(pluginapi.ExecutorRequest{
		AuthID: "a", Model: "tts-1", Format: "openai-speech",
		StorageJSON: credentialJSON(),
		Payload:     []byte(`{"text":"hi","voice_id":"ara"}`),
	}, sender)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if string(out.Payload) != "fake-mp3" || out.Headers.Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("unexpected speech result: %q %v", out.Payload, out.Headers)
	}
	var sent map[string]any
	if err := json.Unmarshal(sender.last.Body, &sent); err != nil {
		t.Fatal(err)
	}
	if sent["voice"] != "alloy" {
		t.Fatalf("Grok voice ara must map back to alloy, got %v", sent["voice"])
	}
}

func TestExecuteUpstreamRefusal(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	sender := &stubSender{resp: pluginapi.HTTPResponse{
		StatusCode: 401,
		Headers:    map[string][]string{"Content-Type": {"application/json"}},
		Body:       []byte(`{"error":{"message":"bad key"}}`),
	}}
	_, err := execute(pluginapi.ExecutorRequest{
		AuthID: "a", Model: "gpt-4o-mini",
		StorageJSON: credentialJSON(),
		Payload:     []byte(`{"messages":[]}`),
	}, sender)
	var detail *pluginabi.Error
	if err == nil || !errors.As(err, &detail) || detail.Code != "invalid_auth" {
		t.Fatalf("expected invalid_auth, got %v", err)
	}
}

func TestHTTPRequestAllowlist(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	sender := &stubSender{resp: okJSON(`{"data":[]}`)}
	out, err := httpRequest(pluginapi.ExecutorHTTPRequest{
		Method: "GET", URL: "https://api.openai.com/v1/models",
		StorageJSON: credentialJSON(),
	}, sender)
	if err != nil {
		t.Fatalf("allowlisted request failed: %v", err)
	}
	if out.StatusCode != 200 {
		t.Fatalf("status = %d", out.StatusCode)
	}
	if sender.last.URL != "https://upstream.example/v1/models" {
		t.Fatalf("request must be re-based onto the credential upstream, got %q", sender.last.URL)
	}
	_, err = httpRequest(pluginapi.ExecutorHTTPRequest{
		Method: "GET", URL: "https://api.openai.com/v1/realtime/sessions",
		StorageJSON: credentialJSON(),
	}, sender)
	var detail *pluginabi.Error
	if err == nil || !errors.As(err, &detail) || detail.Code != "not_supported" {
		t.Fatalf("expected not_supported, got %v", err)
	}
}

func TestConfigureValidation(t *testing.T) {
	if err := configure([]byte("api_base: not-a-url\n")); err == nil {
		t.Fatal("bad api_base should fail")
	}
	if err := configure([]byte("max_concurrency: 0\n")); err == nil {
		t.Fatal("bad max_concurrency should fail")
	}
	if err := configure([]byte("speech_model: ''\n")); err == nil {
		t.Fatal("empty speech_model should fail")
	}
	if err := configure([]byte("api_type: bogus\n")); err == nil {
		t.Fatal("unknown api_type should fail")
	}
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	if getConfig().SpeechModel != "tts-1" || getConfig().ImageModel != "gpt-image-1" {
		t.Fatalf("defaults wrong: %+v", getConfig())
	}
}

func azureCredentialJSON() []byte {
	return []byte(`{"type":"openextra","api_type":"azure","api_key":"az-key","base_url":"https://example.openai.azure.com"}`)
}

func TestPrepareAzureChatRequest(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	plan, err := prepareRequest(pluginapi.ExecutorRequest{
		Model:       "openextra/my-gpt4o",
		StorageJSON: azureCredentialJSON(),
		Payload:     []byte(`{"messages":[{"role":"user","content":"hello"}]}`),
	}, false)
	if err != nil {
		t.Fatalf("prepareRequest: %v", err)
	}
	want := "https://example.openai.azure.com/openai/deployments/my-gpt4o/chat/completions?api-version=" + azureAPIVersion
	if plan.HTTP.URL != want {
		t.Fatalf("URL = %q, want %q", plan.HTTP.URL, want)
	}
	if got := plan.HTTP.Headers.Get("api-key"); got != "az-key" {
		t.Fatalf("api-key header = %q", got)
	}
	if got := plan.HTTP.Headers.Get("Authorization"); got != "" {
		t.Fatalf("azure must not send bearer auth, got %q", got)
	}
}

func TestPrepareAzureImageRequest(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	plan, err := prepareRequest(pluginapi.ExecutorRequest{
		Model:       "my-img",
		Format:      "openai-image",
		StorageJSON: azureCredentialJSON(),
		Payload:     []byte(`{"prompt":"a cat"}`),
	}, true)
	if err != nil {
		t.Fatalf("prepareRequest: %v", err)
	}
	if !strings.Contains(plan.HTTP.URL, "/openai/deployments/my-img/images/generations?") {
		t.Fatalf("URL = %q", plan.HTTP.URL)
	}
	if !strings.Contains(string(plan.HTTP.Body), `"stream":true`) {
		t.Fatalf("streaming image must set the stream flag: %s", plan.HTTP.Body)
	}
}

func TestPrepareUnknownAdaptorFails(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	_, err := prepareRequest(pluginapi.ExecutorRequest{
		Model:       "x",
		StorageJSON: []byte(`{"type":"openextra","api_type":"bogus","api_key":"k","base_url":"https://example.com"}`),
		Payload:     []byte(`{}`),
	}, false)
	if err == nil {
		t.Fatal("unknown api_type should fail")
	}
}
