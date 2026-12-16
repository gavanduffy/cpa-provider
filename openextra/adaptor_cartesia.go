package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
)

const cartesiaAPIVersion = "2025-04-16"

// cartesiaAdaptor serves Cartesia Sonic TTS (/tts/bytes) and Ink-Whisper STT
// (/stt) using X-API-Key and Cartesia-Version headers.
type cartesiaAdaptor struct {
	openAIAdaptor
}

func init() { RegisterAdaptor(cartesiaAdaptor{}) }

func (cartesiaAdaptor) ID() string          { return "cartesia" }
func (cartesiaAdaptor) DisplayName() string { return "Cartesia" }

const cartesiaDefaultVoiceID = "a0e99841-438c-4a64-b679-ae501e7d6091" // Barbershop Man

func (cartesiaAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "cartesia",
		DisplayName:     "Cartesia (Sonic TTS & Ink-Whisper STT)",
		Category:        "speech",
		DefaultBaseURL:  "https://api.cartesia.ai",
		AuthHeader:      "X-API-Key: <key> + Cartesia-Version",
		AuthHint:        "Cartesia API key from play.cartesia.ai",
		DefaultTTSModel: "sonic-2",
		DefaultSTTModel: "ink-whisper",
		DefaultVoice:    cartesiaDefaultVoiceID,
		Capabilities:    ProviderCapabilities{Chat: false, Images: false, TTS: true, STT: true, Discovery: false},
		TTSModels: []ModelPreset{
			{ID: "sonic-3", Name: "Sonic 3", Kind: "tts", Description: "Latest ultra-low-latency expressive Cartesia TTS"},
			{ID: "sonic-2", Name: "Sonic 2", Kind: "tts", Description: "Flagship low-latency multilingual Sonic 2"},
			{ID: "sonic-turbo", Name: "Sonic Turbo", Kind: "tts", Description: "Sub-40ms streaming TTS"},
			{ID: "sonic-multilingual", Name: "Sonic Multilingual", Kind: "tts", Description: "Multilingual voice synthesis"},
		},
		STTModels: []ModelPreset{
			{ID: "ink-whisper", Name: "Ink-Whisper", Kind: "stt", Description: "Ultra-fast Cartesia streaming/batch Whisper STT"},
		},
		Voices: []VoicePreset{
			{ID: "a0e99841-438c-4a64-b679-ae501e7d6091", Name: "Barbershop Man", Description: "Warm conversational male"},
			{ID: "f786b574-daa5-4673-aa0c-cbe3e8534c02", Name: "Katie", Description: "Clear friendly female"},
			{ID: "694f9389-aac1-45b6-b726-9d9369183238", Name: "Sarah (Soothing)", Description: "Calm, gentle female"},
			{ID: "79a125e8-cd45-4c13-8a67-188112f4dd22", Name: "British Lady", Description: "Polished British female"},
		},
		OutputFormats: []string{"mp3", "wav", "pcm"},
		Notes:         "Authenticates with X-API-Key and Cartesia-Version: " + cartesiaAPIVersion + ". Accepts any Cartesia voice UUID.",
		DocsURL:       "https://docs.cartesia.ai/api-reference/tts/bytes",
	}
}

func (cartesiaAdaptor) Headers(c credential) map[string]string {
	return map[string]string{
		"X-API-Key":        c.APIKey,
		"Cartesia-Version": cartesiaAPIVersion,
		"User-Agent":       "openextra-cpa-plugin/" + pluginVersion,
	}
}

func (cartesiaAdaptor) ModelsPath() string { return "" }

func (cartesiaAdaptor) ChatPath(model string) (string, error) {
	return "", pluginabi.NewError("not_supported", "Cartesia only supports TTS and STT", http.StatusNotImplemented)
}

func (cartesiaAdaptor) PrepareChat(payload []byte, model string) ([]byte, error) {
	return nil, pluginabi.NewError("not_supported", "Cartesia only supports TTS and STT", http.StatusNotImplemented)
}

func (cartesiaAdaptor) ImagePath(model string, edits bool) (string, error) {
	return "", pluginabi.NewError("not_supported", "Cartesia does not offer image generation", http.StatusNotImplemented)
}

func (cartesiaAdaptor) PrepareImage(payload []byte, model, contentType string, stream bool) ([]byte, string, error) {
	return nil, "", pluginabi.NewError("not_supported", "Cartesia does not offer image generation", http.StatusNotImplemented)
}

func (cartesiaAdaptor) SpeechPath(model string) (string, error) { return "/tts/bytes", nil }

func (a cartesiaAdaptor) PrepareSpeech(payload []byte, model string) ([]byte, error) {
	plan, err := a.BuildSpeechRequest(credential{}, payload, model)
	if err != nil {
		return nil, err
	}
	return plan.Body, nil
}

func (cartesiaAdaptor) BuildSpeechRequest(c credential, payload []byte, model string) (SpeechPlan, error) {
	in, err := parseSpeechInput(payload)
	if err != nil {
		return SpeechPlan{}, err
	}
	selectedModel := firstNonEmpty(stripModelPrefix(model), in.Model, c.SpeechModel, "sonic-2")
	voice := firstNonEmpty(in.Voice, c.DefaultVoice, cartesiaDefaultVoiceID)
	if isGenericVoicePlaceholder(voice) {
		voice = firstNonEmpty(c.DefaultVoice, cartesiaDefaultVoiceID)
	}
	var outFmt map[string]any
	switch in.Format {
	case "wav":
		outFmt = map[string]any{"container": "wav", "encoding": "pcm_s16le", "sample_rate": 44100}
	case "pcm":
		outFmt = map[string]any{"container": "raw", "encoding": "pcm_s16le", "sample_rate": 24000}
	default:
		outFmt = map[string]any{"container": "mp3", "bit_rate": 128000, "sample_rate": 44100}
	}
	doc := map[string]any{
		"model_id":      selectedModel,
		"transcript":    in.Text,
		"voice":         map[string]any{"mode": "id", "id": voice},
		"output_format": outFmt,
	}
	if in.Language != "" {
		doc["language"] = in.Language
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return SpeechPlan{}, pluginabi.NewError("invalid_request", "cannot encode Cartesia TTS request", 400)
	}
	return SpeechPlan{
		Path:        "/tts/bytes",
		Body:        body,
		ContentType: "application/json",
	}, nil
}

func (cartesiaAdaptor) TranscriptionsPath(model string) (string, error) { return "/stt", nil }

func (cartesiaAdaptor) BuildTranscriptionRequest(c credential, rawBody []byte, contentType, model string) (TranscriptionPlan, error) {
	upload, err := extractMultipartAudio(rawBody, contentType)
	if err != nil {
		return TranscriptionPlan{}, err
	}
	selectedModel := firstNonEmpty(stripModelPrefix(model), upload.Fields["model"], c.STTModel, "ink-whisper")
	fields := map[string]string{"model": selectedModel}
	if lang := strings.TrimSpace(upload.Fields["language"]); lang != "" {
		fields["language"] = lang
	}
	body, outType, err := buildMultipartAudio("file", upload, fields)
	if err != nil {
		return TranscriptionPlan{}, err
	}
	return TranscriptionPlan{
		Path:        "/stt",
		Body:        body,
		ContentType: outType,
	}, nil
}

func (cartesiaAdaptor) ClassifyModel(id string) string { return modelTypeAudio }

func (cartesiaAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "sonic-3", Name: "Cartesia Sonic 3", Type: modelTypeAudio},
		{ID: "sonic-2", Name: "Cartesia Sonic 2", Type: modelTypeAudio},
		{ID: "sonic-turbo", Name: "Cartesia Sonic Turbo", Type: modelTypeAudio},
		{ID: "ink-whisper", Name: "Cartesia Ink-Whisper", Type: modelTypeAudio},
	}
}

func (cartesiaAdaptor) ClaimableSpeechSeeds() []modelSeed {
	return openAIAdaptor{}.ClaimableSpeechSeeds()
}

func (cartesiaAdaptor) HTTPEndpoints() []string {
	return []string{"/tts/bytes", "/stt", "/voices"}
}
