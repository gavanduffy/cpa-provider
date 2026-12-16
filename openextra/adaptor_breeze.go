package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
)

// breezeAdaptor serves Breeze Blue / Breeze TTS 2 (https://api.breeze.blue)
// as well as self-hosted Breeze TTS / MediaTek Breeze-ASR servers.
// Breeze Blue cloud authenticates via "xi-api-key" and uses
// POST /v1/text-to-speech/{voice_id}?output_format={format} with
// {"text": "...", "model_id": "breeze-tts-2"}.
type breezeAdaptor struct {
	openAIAdaptor
}

func init() { RegisterAdaptor(breezeAdaptor{}) }

func (breezeAdaptor) ID() string          { return "breeze" }
func (breezeAdaptor) DisplayName() string { return "Breeze TTS & ASR" }

func (breezeAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "breeze",
		DisplayName:     "Breeze Blue (Breeze TTS 2 & Breeze-ASR)",
		Category:        "speech",
		DefaultBaseURL:  "https://api.breeze.blue",
		AuthHeader:      "xi-api-key: <key>",
		AuthHint:        "Breeze Blue API key (brz_...) or self-hosted key",
		DefaultTTSModel: "breeze-tts-2",
		DefaultSTTModel: "MediaTek-Research/Breeze-ASR-25",
		DefaultVoice:    "default",
		Capabilities:    ProviderCapabilities{Chat: false, Images: false, TTS: true, STT: true, Discovery: false},
		TTSModels: []ModelPreset{
			{ID: "breeze-tts-2", Name: "Breeze TTS 2", Kind: "tts", Description: "3B open-weight natural neural TTS by Breeze Blue"},
			{ID: "breeze-tts-2-multilingual", Name: "Breeze TTS 2 Multilingual", Kind: "tts", Description: "Multilingual Breeze TTS 2 synthesis"},
			{ID: "breeze-tts-1", Name: "Breeze TTS 1", Kind: "tts", Description: "Classic Breeze TTS model"},
		},
		STTModels: []ModelPreset{
			{ID: "MediaTek-Research/Breeze-ASR-25", Name: "Breeze-ASR-25", Kind: "stt", Description: "MediaTek Research Breeze-ASR-25 (self-hosted OpenAI-compat endpoint)"},
			{ID: "MediaTek-Research/Breeze-ASR-26", Name: "Breeze-ASR-26", Kind: "stt", Description: "MediaTek Research Breeze-ASR-26 (Taiwanese Mandarin & code-switching)"},
		},
		Voices: []VoicePreset{
			{ID: "default", Name: "Default Breeze Voice", Description: "Enter a Breeze voice ID (voc_...) from your Breeze console"},
		},
		OutputFormats: []string{"mp3", "wav", "flac", "opus", "aac", "pcm"},
		Notes:         "Uses xi-api-key header and POST /v1/text-to-speech/{voice_id}?output_format=... for Breeze Blue cloud, or set base_url + endpoint override for local breeze_infer / Breeze-ASR.",
		DocsURL:       "https://breezeblue.ai/",
	}
}

func (breezeAdaptor) Headers(c credential) map[string]string {
	return map[string]string{
		"xi-api-key": c.APIKey,
		"User-Agent": "openextra-cpa-plugin/" + pluginVersion,
	}
}

func (breezeAdaptor) ModelsPath() string { return "" }

func (breezeAdaptor) ChatPath(model string) (string, error) {
	return "", pluginabi.NewError("not_supported", "Breeze adaptor serves TTS and ASR", http.StatusNotImplemented)
}

func (breezeAdaptor) PrepareChat(payload []byte, model string) ([]byte, error) {
	return nil, pluginabi.NewError("not_supported", "Breeze adaptor serves TTS and ASR", http.StatusNotImplemented)
}

func (breezeAdaptor) ImagePath(model string, edits bool) (string, error) {
	return "", pluginabi.NewError("not_supported", "Breeze adaptor does not offer image generation", http.StatusNotImplemented)
}

func (breezeAdaptor) PrepareImage(payload []byte, model, contentType string, stream bool) ([]byte, string, error) {
	return nil, "", pluginabi.NewError("not_supported", "Breeze adaptor does not offer image generation", http.StatusNotImplemented)
}

func (breezeAdaptor) SpeechPath(model string) (string, error) {
	return "/v1/text-to-speech/default", nil
}

func (a breezeAdaptor) PrepareSpeech(payload []byte, model string) ([]byte, error) {
	plan, err := a.BuildSpeechRequest(credential{}, payload, model)
	if err != nil {
		return nil, err
	}
	return plan.Body, nil
}

func (breezeAdaptor) BuildSpeechRequest(c credential, payload []byte, model string) (SpeechPlan, error) {
	in, err := parseSpeechInput(payload)
	if err != nil {
		return SpeechPlan{}, err
	}
	voice := firstNonEmpty(in.Voice, c.DefaultVoice, "default")
	voice = strings.TrimSpace(voice)
	if strings.ContainsAny(voice, "/?#\r\n\t ") {
		return SpeechPlan{}, pluginabi.NewError("invalid_request", "invalid Breeze voice_id", 400)
	}
	selectedModel := firstNonEmpty(stripModelPrefix(model), in.Model, c.SpeechModel, "breeze-tts-2")
	format := firstNonEmpty(in.Format, "mp3")
	switch format {
	case "mp3", "wav", "flac", "opus", "aac", "pcm":
	default:
		format = "mp3"
	}
	doc := map[string]any{
		"text":     in.Text,
		"model_id": selectedModel,
	}
	if in.Speed != nil && *in.Speed > 0 {
		doc["speed"] = *in.Speed
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return SpeechPlan{}, pluginabi.NewError("invalid_request", "cannot encode Breeze TTS request", 400)
	}
	path := "/v1/text-to-speech/" + url.PathEscape(voice) + "?output_format=" + url.QueryEscape(format)
	return SpeechPlan{
		Path:        path,
		Body:        body,
		ContentType: "application/json",
	}, nil
}

func (breezeAdaptor) TranscriptionsPath(model string) (string, error) {
	return "/v1/audio/transcriptions", nil
}

func (breezeAdaptor) ClassifyModel(id string) string { return modelTypeAudio }

func (breezeAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "breeze-tts-2", Name: "Breeze TTS 2", Type: modelTypeAudio},
		{ID: "breeze-tts-2-multilingual", Name: "Breeze TTS 2 Multilingual", Type: modelTypeAudio},
		{ID: "MediaTek-Research/Breeze-ASR-25", Name: "Breeze-ASR-25", Type: modelTypeAudio},
		{ID: "MediaTek-Research/Breeze-ASR-26", Name: "Breeze-ASR-26", Type: modelTypeAudio},
	}
}

func (breezeAdaptor) ClaimableSpeechSeeds() []modelSeed {
	return openAIAdaptor{}.ClaimableSpeechSeeds()
}

func (breezeAdaptor) HTTPEndpoints() []string {
	return []string{"/v1/text-to-speech", "/v1/voices", "/v1/audio/transcriptions", "/v1/audio/speech"}
}
