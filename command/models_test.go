package main

import (
	"net/http"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

type modelListSender struct {
	requests  []pluginapi.HTTPRequest
	responses map[string]pluginapi.HTTPResponse
}

func (s *modelListSender) Do(req pluginapi.HTTPRequest) (pluginapi.HTTPResponse, error) {
	s.requests = append(s.requests, req)
	if resp, ok := s.responses[req.URL]; ok {
		return resp, nil
	}
	return pluginapi.HTTPResponse{StatusCode: http.StatusServiceUnavailable}, nil
}

func TestGoPlanAllowlistContainsPublishedModels(t *testing.T) {
	if len(goPlanModelIDs) != 67 {
		t.Fatalf("Go model allowlist has %d models, want 67", len(goPlanModelIDs))
	}
	for _, id := range []string{
		"xiaomi/mimo-v2.6-pro",
		"minimax/minimax-m4",
		"stealth/tinsel-alpha:free",
		"recursive/flint-v1.1:free",
		"reflection/beam-contributor:free",
		"amazon/ergo-1.0",
		"subquadratic/subq-savant-1.4",
		"thinkingmachines/inkling-2-small",
	} {
		if !isGoModel(id) {
			t.Errorf("%q is missing from the Go plan allowlist", id)
		}
	}
	for _, model := range fallbackModels {
		if !isGoModel(model.ID) {
			t.Errorf("fallback model %q is outside the Go plan allowlist", model.ID)
		}
	}
}

func TestModelsForAuthUsesWorkerCatalog(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	workerURL := "https://cmdgo-models.egavanduffy-03d.workers.dev/v1/models"
	sender := &modelListSender{responses: map[string]pluginapi.HTTPResponse{
		workerURL: {
			StatusCode: http.StatusOK,
			Body: []byte(`{"object":"list","data":[
				{"id":"stealth/tinsel-alpha:free","name":"Tinsel Alpha","context_window":1048576},
				{"id":"minimax/minimax-m4","name":"MiniMax M4","context_window":1048576},
				{"id":"brand-new/future-go-model","name":"Future Go Model","context_window":512000}
			]}`),
		},
	}}
	response, err := modelsForAuth(pluginapi.AuthModelRequest{
		StorageJSON: []byte(`{"type":"command","api_key":"user_test"}`),
	}, sender)
	if err != nil {
		t.Fatal(err)
	}
	if len(sender.requests) != 1 || sender.requests[0].URL != workerURL {
		t.Fatalf("unexpected model catalog requests: %+v", sender.requests)
	}
	got := map[string]pluginapi.ModelInfo{}
	for _, model := range response.Models {
		got[model.ID] = model
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 models from worker catalog, got %d: %v", len(got), got)
	}
	if got["brand-new/future-go-model"].ContextLength != 512000 || got["brand-new/future-go-model"].DisplayName != "Future Go Model" {
		t.Fatalf("unexpected future model info: %+v", got["brand-new/future-go-model"])
	}
}

func TestModelsForAuthFiltersProviderCatalogToGoPlan(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	providerURL := "https://api.commandcode.ai/provider/v1/models"
	sender := &modelListSender{responses: map[string]pluginapi.HTTPResponse{
		providerURL: {
			StatusCode: http.StatusOK,
			Body: []byte(`{"data":[
				{"id":"tencent/hy4-flash","name":"Tencent Hy4 Flash","context_length":262144},
				{"id":"claude-sonnet-5-5","name":"Claude Sonnet 5.5","context_length":1000000},
				{"id":"deepseek/deepseek-v4.1-flash-ultrafast","name":"DeepSeek V4.1 Flash Ultrafast"},
				{"id":"Qwen/Qwen3.8-Max","name":"Qwen 3.8 Max","context_length":1000000},
				{"id":"MiniMaxAI/MiniMax-M3","name":"MiniMax M3","context_length":200000},
				{"id":"minimax/minimax-m4","name":"MiniMax M4","context_length":1048576},
				{"id":"xiaomi/mimo-v2.6-pro","name":"Xiaomi MiMo V2.6 Pro","context_length":1000000}
			]}`),
		},
	}}
	response, err := modelsForAuth(pluginapi.AuthModelRequest{
		StorageJSON: []byte(`{"type":"commandcode-go","api_key":"user_test"}`),
	}, sender)
	if err != nil {
		t.Fatal(err)
	}
	if len(sender.requests) != 2 || sender.requests[1].URL != providerURL {
		t.Fatalf("expected fallback to provider catalog, got requests: %+v", sender.requests)
	}
	got := map[string]bool{}
	for _, model := range response.Models {
		got[model.ID] = true
	}
	for _, id := range []string{"tencent/hy4-flash", "Qwen/Qwen3.8-Max", "MiniMaxAI/MiniMax-M3", "minimax/minimax-m4", "xiaomi/mimo-v2.6-pro"} {
		if !got[id] {
			t.Errorf("Go model %q was not returned", id)
		}
	}
	if len(got) != 5 {
		t.Fatalf("higher-plan models leaked into Go results: %v", got)
	}
}

func TestModelsForAuthFallsBackToStaticWhenBothEndpointsFail(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	sender := &modelListSender{responses: map[string]pluginapi.HTTPResponse{}}
	response, err := modelsForAuth(pluginapi.AuthModelRequest{
		StorageJSON: []byte(`{"type":"command","api_key":"user_test"}`),
	}, sender)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Models) != len(fallbackModels) {
		t.Fatalf("expected %d fallback models, got %d", len(fallbackModels), len(response.Models))
	}
}
