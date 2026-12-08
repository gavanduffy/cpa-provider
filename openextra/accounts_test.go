package main

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestManagementRoutesCoverMedia(t *testing.T) {
	routes := managementRoutes()
	seen := map[string]map[string]bool{}
	for _, r := range routes {
		if seen[r["path"]] == nil {
			seen[r["path"]] = map[string]bool{}
		}
		seen[r["path"]][r["method"]] = true
	}
	for _, path := range []string{accountsPath, speechPath, transcriptionsPath, imagesPath} {
		if !seen[path][http.MethodGet] || !seen[path][http.MethodPost] {
			t.Fatalf("route %s lacks GET+POST: %v", path, seen[path])
		}
	}
}

func TestHandleMediaValidationFirst(t *testing.T) {
	sender := &stubSender{resp: okJSON(`{}`)}
	out, err := handleMedia(pluginapi.ManagementRequest{
		Method: http.MethodPost, Path: speechPath, Body: []byte(`{"input":""}`),
	}, "", sender)
	if err != nil {
		t.Fatal(err)
	}
	if out.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty input must 400 before credential lookup, got %d", out.StatusCode)
	}
	out, err = handleMedia(pluginapi.ManagementRequest{
		Method: http.MethodPost, Path: imagesPath, Body: []byte(`{"size":"1024x1024"}`),
	}, "", sender)
	if err != nil {
		t.Fatal(err)
	}
	if out.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing prompt must 400, got %d", out.StatusCode)
	}
	out, err = handleMedia(pluginapi.ManagementRequest{
		Method: http.MethodPost, Path: transcriptionsPath,
		Headers: http.Header{"Content-Type": {"application/json"}},
		Body:    []byte(`{}`),
	}, "", sender)
	if err != nil {
		t.Fatal(err)
	}
	if out.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-multipart transcription must 400, got %d", out.StatusCode)
	}
	if _, err := handleMedia(pluginapi.ManagementRequest{Method: http.MethodDelete, Path: speechPath}, "", sender); err != nil {
		t.Fatal(err)
	}
}

func TestTranscriptionFields(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("model", "whisper-1")
	_ = writer.WriteField("credential", "work")
	part, _ := writer.CreateFormFile("file", "a.mp3")
	_, _ = part.Write([]byte("fake-audio"))
	_ = writer.Close()
	model, selector := transcriptionFields(body.Bytes(), writer.FormDataContentType())
	if model != "whisper-1" || selector != "work" {
		t.Fatalf("fields = %q %q", model, selector)
	}
}

func TestMediaErrorMapping(t *testing.T) {
	out := mediaError(pluginabi.NewError("invalid_auth", "bad key", 401))
	if out.StatusCode != 401 || !strings.Contains(string(out.Body), "bad key") {
		t.Fatalf("unexpected media error: %d %s", out.StatusCode, out.Body)
	}
	out = mediaError(pluginabi.NewError("upstream_error", "broke", 502))
	if out.StatusCode != 502 {
		t.Fatalf("status = %d", out.StatusCode)
	}
}

func TestModelsForAuthFallsBackToStatic(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	// Upstream without /v1/models: the static catalogue keeps the provider usable.
	sender := &stubSender{resp: pluginapi.HTTPResponse{StatusCode: 404, Body: []byte(`{}`)}}
	resp, err := modelsForAuth(pluginapi.AuthModelRequest{StorageJSON: credentialJSON()}, sender)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Provider != providerID || len(resp.Models) == 0 {
		t.Fatalf("fallback failed: %+v", resp)
	}
}

func TestModelsForAuthClassifies(t *testing.T) {
	if err := configure([]byte("claim_speech_models: true\n")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	sender := &stubSender{resp: okJSON(`{"data":[{"id":"gpt-4o-mini"},{"id":"gpt-image-1"},{"id":"tts-1"},{"id":"whisper-1"},{"id":"gpt-image-1"}]}`)}
	resp, err := modelsForAuth(pluginapi.AuthModelRequest{StorageJSON: credentialJSON()}, sender)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]string{}
	for _, m := range resp.Models {
		byID[m.ID] = m.Type
	}
	if len(byID) != 4 {
		t.Fatalf("dedupe failed: %v", byID)
	}
	if byID["gpt-image-1"] != modelTypeImage || byID["tts-1"] != modelTypeAudio || byID["gpt-4o-mini"] != modelTypeChat {
		t.Fatalf("classification wrong: %v", byID)
	}
}
