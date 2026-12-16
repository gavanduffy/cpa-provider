package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
)

// openAIAdaptor serves stock OpenAI-compatible upstreams: OpenAI itself,
// OpenRouter, Ollama, vLLM and anything else speaking the OpenAI REST shape.
type openAIAdaptor struct{}

func init() { RegisterAdaptor(openAIAdaptor{}) }

func (openAIAdaptor) ID() string          { return "openai" }
func (openAIAdaptor) DisplayName() string { return "OpenAI-compatible" }

func (openAIAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "openai",
		DisplayName:     "OpenAI / Compatible",
		Category:        "multimodal",
		DefaultBaseURL:  "https://api.openai.com",
		AuthHeader:      "Authorization: Bearer <key>",
		AuthHint:        "OpenAI API key (sk-...) or any OpenAI-compatible key",
		DefaultTTSModel: "gpt-4o-mini-tts",
		DefaultSTTModel: "gpt-4o-mini-transcribe",
		DefaultVoice:    "alloy",
		Capabilities:    ProviderCapabilities{Chat: true, Images: true, TTS: true, STT: true, Discovery: true},
		TTSModels: []ModelPreset{
			{ID: "gpt-4o-mini-tts", Name: "GPT-4o mini TTS", Kind: "tts", Description: "Expressive neural TTS with instruction steering"},
			{ID: "tts-1", Name: "TTS-1", Kind: "tts", Description: "Low-latency OpenAI speech synthesis"},
			{ID: "tts-1-hd", Name: "TTS-1 HD", Kind: "tts", Description: "High-definition OpenAI speech synthesis"},
		},
		STTModels: []ModelPreset{
			{ID: "gpt-4o-transcribe", Name: "GPT-4o Transcribe", Kind: "stt", Description: "Highest-accuracy OpenAI speech-to-text"},
			{ID: "gpt-4o-mini-transcribe", Name: "GPT-4o mini Transcribe", Kind: "stt", Description: "Fast, cost-effective OpenAI transcription"},
			{ID: "whisper-1", Name: "Whisper 1", Kind: "stt", Description: "Classic multilingual Whisper transcription"},
		},
		Voices: []VoicePreset{
			{ID: "alloy", Name: "Alloy"}, {ID: "ash", Name: "Ash"}, {ID: "ballad", Name: "Ballad"},
			{ID: "coral", Name: "Coral"}, {ID: "echo", Name: "Echo"}, {ID: "fable", Name: "Fable"},
			{ID: "onyx", Name: "Onyx"}, {ID: "nova", Name: "Nova"}, {ID: "sage", Name: "Sage"},
			{ID: "shimmer", Name: "Shimmer"}, {ID: "verse", Name: "Verse"},
		},
		OutputFormats: []string{"mp3", "opus", "aac", "flac", "wav", "pcm"},
		Notes:         "Works with OpenAI, OpenRouter, Ollama, vLLM, LiteLLM, or any OpenAI-compatible server.",
		DocsURL:       "https://platform.openai.com/docs/guides/text-to-speech",
	}
}

func (openAIAdaptor) Headers(c credential) map[string]string {
	h := map[string]string{
		"Authorization": "Bearer " + c.APIKey,
		"User-Agent":    "openextra-cpa-plugin/" + pluginVersion,
	}
	if c.Organization != "" {
		h["OpenAI-Organization"] = c.Organization
	}
	if c.Project != "" {
		h["OpenAI-Project"] = c.Project
	}
	return h
}

func (openAIAdaptor) ModelsPath() string { return "/v1/models" }

func (openAIAdaptor) ChatPath(model string) (string, error) { return "/v1/chat/completions", nil }

func (openAIAdaptor) PrepareChat(payload []byte, model string) ([]byte, error) {
	model = stripModelPrefix(model)
	if model == "" {
		return nil, pluginabi.NewError("invalid_request", "model is required", 400)
	}
	if len(bytes.TrimSpace(payload)) == 0 {
		return nil, pluginabi.NewError("invalid_request", "empty chat completion request", 400)
	}
	doc := make(map[string]any)
	if err := json.Unmarshal(payload, &doc); err != nil {
		return nil, pluginabi.NewError("invalid_request", "invalid chat completion request", 400)
	}
	doc["model"] = model
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, pluginabi.NewError("invalid_request", "cannot encode chat completion request", 400)
	}
	return raw, nil
}

func (openAIAdaptor) ImagePath(model string, edits bool) (string, error) {
	if edits {
		return "/v1/images/edits", nil
	}
	return "/v1/images/generations", nil
}

func (openAIAdaptor) PrepareImage(payload []byte, model, contentType string, stream bool) ([]byte, string, error) {
	model = stripModelPrefix(model)
	if model == "" {
		return nil, "", pluginabi.NewError("invalid_request", "model is required", 400)
	}
	if len(bytes.TrimSpace(payload)) == 0 {
		return nil, "", pluginabi.NewError("invalid_request", "empty image request", 400)
	}
	if json.Valid(payload) {
		var doc map[string]any
		if err := json.Unmarshal(payload, &doc); err != nil {
			return nil, "", pluginabi.NewError("invalid_request", "invalid image request", 400)
		}
		doc["model"] = model
		if stream {
			doc["stream"] = true
		} else {
			delete(doc, "stream")
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			return nil, "", pluginabi.NewError("invalid_request", "cannot encode image request", 400)
		}
		return raw, "application/json", nil
	}
	var extra map[string]string
	if stream {
		extra = map[string]string{"stream": "true"}
	}
	return restampMultipartModel(payload, model, contentType, extra)
}

func (openAIAdaptor) SpeechPath(model string) (string, error) { return "/v1/audio/speech", nil }

func (openAIAdaptor) PrepareSpeech(payload []byte, model string) ([]byte, error) {
	return speechUpstreamBody(payload, model)
}

func (openAIAdaptor) TranscriptionsPath(model string) (string, error) {
	return "/v1/audio/transcriptions", nil
}

func (openAIAdaptor) ClassifyModel(id string) string { return classifyOpenAIModel(id) }

func (openAIAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "gpt-4o-mini", Name: "GPT-4o mini", Type: modelTypeChat},
		{ID: "gpt-image-1", Name: "GPT Image 1", Type: modelTypeImage},
		{ID: "whisper-1", Name: "Whisper 1", Type: modelTypeAudio},
	}
}

func (openAIAdaptor) ClaimableSpeechSeeds() []modelSeed {
	return []modelSeed{
		{ID: "tts-1", Name: "TTS 1", Type: modelTypeAudio},
		{ID: "tts-1-hd", Name: "TTS 1 HD", Type: modelTypeAudio},
		{ID: "gpt-4o-mini-tts", Name: "GPT-4o mini TTS", Type: modelTypeAudio},
		{ID: "grok-tts", Name: "Grok TTS", Type: modelTypeAudio},
	}
}

func (openAIAdaptor) HTTPEndpoints() []string {
	return []string{
		"/v1/chat/completions",
		"/v1/completions",
		"/v1/models",
		"/v1/audio/speech",
		"/v1/audio/transcriptions",
		"/v1/audio/translations",
		"/v1/images/generations",
		"/v1/images/edits",
		"/v1/images/variations",
		"/v1/embeddings",
	}
}

func (openAIAdaptor) MapError(status int, body []byte) error { return upstreamError(status, body) }

// classifyOpenAIModel maps an upstream model id onto a registry type using
// well-known OpenAI families. Unknown ids default to chat; providers serving
// other families keep working for chat and can still be addressed for media
// endpoints by explicit model name through the executor.
func classifyOpenAIModel(id string) string {
	lower := strings.ToLower(strings.TrimSpace(id))
	base := lower
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = strings.TrimSpace(base[i+1:])
	}
	if strings.HasPrefix(base, "gpt-image-") || strings.HasPrefix(base, "dall-e") {
		return modelTypeImage
	}
	if strings.HasPrefix(base, "tts-") || strings.HasSuffix(base, "-tts") ||
		strings.HasPrefix(base, "whisper") || strings.HasPrefix(base, "gpt-4o-transcribe") ||
		strings.HasPrefix(base, "gpt-4o-mini-transcribe") {
		return modelTypeAudio
	}
	return modelTypeChat
}

// openaiSpeechVoices maps CPA's normalized Grok voice ids back onto OpenAI
// voice names. CPA's speech endpoint maps OpenAI voices onto Grok voices
// before the executor runs, so the forward must reverse that mapping.
// Unknown ids pass through so provider-native voices keep working.
var grokToOpenAIVoice = map[string]string{
	"ara": "alloy", "orion": "ash", "luna": "ballad", "celeste": "coral",
	"rex": "echo", "sal": "fable", "leo": "onyx", "eve": "nova",
	"iris": "sage", "aurora": "shimmer", "lumen": "verse",
}

func openAIVoice(voiceID string) string {
	voiceID = strings.TrimSpace(voiceID)
	if voiceID == "" {
		return "alloy"
	}
	if mapped, ok := grokToOpenAIVoice[strings.ToLower(voiceID)]; ok {
		return mapped
	}
	return voiceID
}

// openerHeaders is the shared Authorization + User-Agent base. Adaptors with
// different auth schemes (api-key headers, query tokens) define their own.
func openerHeaders(c credential) http.Header {
	h := http.Header{
		"Authorization": {"Bearer " + c.APIKey},
		"User-Agent":    {"openextra-cpa-plugin/" + pluginVersion},
	}
	if c.Organization != "" {
		h.Set("OpenAI-Organization", c.Organization)
	}
	if c.Project != "" {
		h.Set("OpenAI-Project", c.Project)
	}
	return h
}

// speechUpstreamBody converts CPA's xAI-shaped speech payload
// ({text, voice_id, language, output_format}) back into OpenAI's
// /v1/audio/speech shape ({model, input, voice, response_format, speed}).
func speechUpstreamBody(payload []byte, upstreamModel string) ([]byte, error) {
	var in struct {
		Text           string          `json:"text"`
		Input          string          `json:"input"`
		VoiceID        string          `json:"voice_id"`
		Voice          string          `json:"voice"`
		Language       string          `json:"language"`
		Speed          *float64        `json:"speed"`
		ResponseFormat string          `json:"response_format"`
		OutputFormat   json.RawMessage `json:"output_format"`
	}
	if err := json.Unmarshal(payload, &in); err != nil {
		return nil, pluginabi.NewError("invalid_request", "invalid speech request", 400)
	}
	text := firstNonEmpty(in.Text, in.Input)
	if strings.TrimSpace(text) == "" {
		return nil, pluginabi.NewError("invalid_request", "speech input is required", 400)
	}
	out := map[string]any{
		"model": upstreamModel,
		"input": text,
		"voice": openAIVoice(firstNonEmpty(in.VoiceID, in.Voice)),
	}
	if in.Speed != nil && *in.Speed > 0 {
		out["speed"] = *in.Speed
	}
	if format := firstNonEmpty(in.ResponseFormat, speechResponseFormat(in.OutputFormat)); format != "" {
		out["response_format"] = strings.ToLower(format)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, pluginabi.NewError("invalid_request", "cannot encode speech request", 400)
	}
	return raw, nil
}

// speechResponseFormat converts CPA's output_format object ({codec,
// sample_rate}) back into OpenAI's response_format string. Non-PCM codecs
// map 1:1; PCM details are dropped because OpenAI's speech endpoint only
// takes a format name.
func speechResponseFormat(raw json.RawMessage) string {
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return strings.ToLower(strings.TrimSpace(text))
	}
	var obj struct {
		Codec string `json:"codec"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(obj.Codec))
}
