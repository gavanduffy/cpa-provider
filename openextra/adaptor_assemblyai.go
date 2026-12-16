package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

var (
	assemblyAIPollInterval = 1500 * time.Millisecond
	assemblyAIMaxPolls     = 80 // ~2 minutes max wait
)

// assemblyAIAdaptor serves AssemblyAI's asynchronous speech-to-text API
// (https://api.assemblyai.com). AssemblyAI authenticates with a bare
// "Authorization: <api_key>" header (no "Bearer " prefix) and transcribes via:
// 1. POST /v2/upload (raw audio bytes) -> {"upload_url": "..."}
// 2. POST /v2/transcript ({"audio_url", "speech_model", ...}) -> {"id": "..."}
// 3. Poll GET /v2/transcript/{id} until status == "completed" or "error".
type assemblyAIAdaptor struct {
	openAIAdaptor
}

func init() { RegisterAdaptor(assemblyAIAdaptor{}) }

func (assemblyAIAdaptor) ID() string          { return "assemblyai" }
func (assemblyAIAdaptor) DisplayName() string { return "AssemblyAI" }

func (assemblyAIAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "assemblyai",
		DisplayName:     "AssemblyAI (Universal-2, Slam-1, Nano STT)",
		Category:        "speech",
		DefaultBaseURL:  "https://api.assemblyai.com",
		AuthHeader:      "Authorization: <key>",
		AuthHint:        "AssemblyAI API key from assemblyai.com/app",
		DefaultSTTModel: "universal",
		Capabilities:    ProviderCapabilities{Chat: false, Images: false, TTS: false, STT: true, Discovery: false},
		STTModels: []ModelPreset{
			{ID: "universal", Name: "Universal-2", Kind: "stt", Description: "AssemblyAI flagship high-accuracy multilingual STT"},
			{ID: "slam-1", Name: "Slam-1", Kind: "stt", Description: "Speech-language model for highest English accuracy & context prompting"},
			{ID: "best", Name: "Best", Kind: "stt", Description: "Highest accuracy AssemblyAI tier"},
			{ID: "nano", Name: "Nano", Kind: "stt", Description: "Fast, cost-effective multilingual STT (99 languages)"},
		},
		Notes:   "Automatically handles AssemblyAI's upload (/v2/upload), transcript job creation (/v2/transcript), and polling, returning OpenAI-compatible {text} JSON.",
		DocsURL: "https://www.assemblyai.com/docs/api-reference/transcripts/submit",
	}
}

func (assemblyAIAdaptor) Headers(c credential) map[string]string {
	return map[string]string{
		"Authorization": c.APIKey,
		"User-Agent":    "openextra-cpa-plugin/" + pluginVersion,
	}
}

func (assemblyAIAdaptor) ModelsPath() string { return "" }

func (assemblyAIAdaptor) ChatPath(model string) (string, error) {
	return "", pluginabi.NewError("not_supported", "AssemblyAI only supports speech-to-text transcription", http.StatusNotImplemented)
}

func (assemblyAIAdaptor) PrepareChat(payload []byte, model string) ([]byte, error) {
	return nil, pluginabi.NewError("not_supported", "AssemblyAI only supports speech-to-text transcription", http.StatusNotImplemented)
}

func (assemblyAIAdaptor) ImagePath(model string, edits bool) (string, error) {
	return "", pluginabi.NewError("not_supported", "AssemblyAI does not offer image generation", http.StatusNotImplemented)
}

func (assemblyAIAdaptor) PrepareImage(payload []byte, model, contentType string, stream bool) ([]byte, string, error) {
	return nil, "", pluginabi.NewError("not_supported", "AssemblyAI does not offer image generation", http.StatusNotImplemented)
}

func (assemblyAIAdaptor) SpeechPath(model string) (string, error) {
	return "", pluginabi.NewError("not_supported", "AssemblyAI is a speech-to-text provider and does not offer TTS", http.StatusNotImplemented)
}

func (assemblyAIAdaptor) PrepareSpeech(payload []byte, model string) ([]byte, error) {
	return nil, pluginabi.NewError("not_supported", "AssemblyAI is a speech-to-text provider and does not offer TTS", http.StatusNotImplemented)
}

func (assemblyAIAdaptor) TranscriptionsPath(model string) (string, error) {
	return "/v2/transcript", nil
}

func (a assemblyAIAdaptor) ExecuteTranscription(c credential, rawBody []byte, contentType, model string, sender httpSender) ([]byte, error) {
	upload, err := extractMultipartAudio(rawBody, contentType)
	if err != nil {
		return nil, err
	}

	// Step 1: Upload raw audio bytes to /v2/upload.
	uploadHeaders := adaptorHeaders(a, c)
	uploadHeaders.Set("Content-Type", "application/octet-stream")
	upResp, err := sender.Do(pluginapi.HTTPRequest{
		Method:  http.MethodPost,
		URL:     c.apiBase() + "/v2/upload",
		Headers: uploadHeaders,
		Body:    upload.Data,
	})
	if err != nil {
		return nil, pluginabi.NewError("transport_error", "AssemblyAI upload transport failed", http.StatusBadGateway)
	}
	if upResp.StatusCode < 200 || upResp.StatusCode >= 300 {
		return nil, a.MapError(upResp.StatusCode, upResp.Body)
	}
	var upDoc struct {
		UploadURL string `json:"upload_url"`
	}
	if err := json.Unmarshal(upResp.Body, &upDoc); err != nil || strings.TrimSpace(upDoc.UploadURL) == "" {
		return nil, pluginabi.NewError("upstream_error", "AssemblyAI upload did not return an upload_url", http.StatusBadGateway)
	}

	// Step 2: Create transcript job at /v2/transcript.
	selectedModel := firstNonEmpty(stripModelPrefix(model), upload.Fields["model"], c.STTModel, "universal")
	jobPayload := map[string]any{
		"audio_url":    upDoc.UploadURL,
		"speech_model": selectedModel,
	}
	if lang := strings.TrimSpace(upload.Fields["language"]); lang != "" {
		jobPayload["language_code"] = lang
	} else {
		jobPayload["language_detection"] = true
	}
	if prompt := strings.TrimSpace(upload.Fields["prompt"]); prompt != "" && selectedModel == "slam-1" {
		jobPayload["prompt"] = prompt
	}
	jobBytes, err := json.Marshal(jobPayload)
	if err != nil {
		return nil, pluginabi.NewError("invalid_request", "cannot encode AssemblyAI transcript request", 400)
	}
	txPath, err := resolveEndpoint(c, EndpointTranscriptions, "/v2/transcript")
	if err != nil {
		return nil, err
	}
	createResp, err := sender.Do(pluginapi.HTTPRequest{
		Method:  http.MethodPost,
		URL:     c.apiBase() + txPath,
		Headers: jsonHeaders(a, c),
		Body:    jobBytes,
	})
	if err != nil {
		return nil, pluginabi.NewError("transport_error", "AssemblyAI transcript creation failed", http.StatusBadGateway)
	}
	if createResp.StatusCode < 200 || createResp.StatusCode >= 300 {
		return nil, a.MapError(createResp.StatusCode, createResp.Body)
	}

	type transcriptDoc struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Text   string `json:"text"`
		Error  string `json:"error"`
	}
	var job transcriptDoc
	if err := json.Unmarshal(createResp.Body, &job); err != nil || strings.TrimSpace(job.ID) == "" {
		return nil, pluginabi.NewError("upstream_error", "AssemblyAI did not return a transcript job ID", http.StatusBadGateway)
	}

	// Step 3: Poll GET /v2/transcript/{id} until completed or error.
	lastBody := createResp.Body
	for poll := 0; poll < assemblyAIMaxPolls; poll++ {
		switch strings.ToLower(strings.TrimSpace(job.Status)) {
		case "completed":
			return formatAssemblyAIResult(job.Text, lastBody), nil
		case "error":
			return nil, pluginabi.NewError("upstream_error", firstNonEmpty(job.Error, "AssemblyAI transcription failed"), http.StatusBadGateway)
		}
		if assemblyAIPollInterval > 0 {
			time.Sleep(assemblyAIPollInterval)
		}
		pollResp, err := sender.Do(pluginapi.HTTPRequest{
			Method:  http.MethodGet,
			URL:     c.apiBase() + strings.TrimRight(txPath, "/") + "/" + url.PathEscape(job.ID),
			Headers: adaptorHeaders(a, c),
		})
		if err != nil {
			return nil, pluginabi.NewError("transport_error", "AssemblyAI transcript polling failed", http.StatusBadGateway)
		}
		if pollResp.StatusCode < 200 || pollResp.StatusCode >= 300 {
			return nil, a.MapError(pollResp.StatusCode, pollResp.Body)
		}
		lastBody = pollResp.Body
		job = transcriptDoc{}
		if err := json.Unmarshal(pollResp.Body, &job); err != nil {
			return nil, pluginabi.NewError("upstream_error", "AssemblyAI returned invalid poll JSON", http.StatusBadGateway)
		}
	}
	return nil, pluginabi.NewError("upstream_error", "AssemblyAI transcription timed out while polling", http.StatusGatewayTimeout)
}

func formatAssemblyAIResult(text string, rawBody []byte) []byte {
	var raw json.RawMessage
	if json.Valid(rawBody) {
		raw = rawBody
	}
	out, err := json.Marshal(map[string]any{
		"text":       text,
		"assemblyai": raw,
	})
	if err != nil {
		return rawBody
	}
	return out
}

func (assemblyAIAdaptor) ClassifyModel(id string) string { return modelTypeAudio }

func (assemblyAIAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "universal", Name: "AssemblyAI Universal-2", Type: modelTypeAudio},
		{ID: "slam-1", Name: "AssemblyAI Slam-1", Type: modelTypeAudio},
		{ID: "best", Name: "AssemblyAI Best", Type: modelTypeAudio},
		{ID: "nano", Name: "AssemblyAI Nano", Type: modelTypeAudio},
	}
}

func (assemblyAIAdaptor) ClaimableSpeechSeeds() []modelSeed { return nil }

func (assemblyAIAdaptor) HTTPEndpoints() []string {
	return []string{"/v2/upload", "/v2/transcript"}
}
