package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
)

// fishAdaptor serves Fish Audio's TTS (/v1/tts) and ASR (/v1/asr) APIs.
// Fish Audio selects the model via the "model" HTTP header (e.g. s3-pro,
// s3-pro-free, s2.1-pro, drama-3, s1, speech-1.6, speech-1.5 for TTS;
// transcribe-2-pro for ASR) and targets a voice via "reference_id" in JSON.
type fishAdaptor struct {
	openAIAdaptor
}

func init() { RegisterAdaptor(fishAdaptor{}) }

func (fishAdaptor) ID() string          { return "fish" }
func (fishAdaptor) DisplayName() string { return "Fish Audio" }

func (fishAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "fish",
		DisplayName:     "Fish Audio (Fish TTS & ASR)",
		Category:        "speech",
		DefaultBaseURL:  "https://api.fish.audio",
		AuthHeader:      "Authorization: Bearer <key>",
		AuthHint:        "Fish Audio API key from fish.audio/app/api-keys",
		DefaultTTSModel: "s3-pro",
		DefaultSTTModel: "transcribe-2-pro",
		DefaultVoice:    "",
		Capabilities:    ProviderCapabilities{Chat: false, Images: false, TTS: true, STT: true, Discovery: false},
		TTSModels: []ModelPreset{
			{ID: "s3-pro", Name: "Fish S3 Pro", Kind: "tts", Description: "Latest flagship ultra-natural Fish Audio TTS model"},
			{ID: "s3-pro-free", Name: "Fish S3 Pro (Free Tier)", Kind: "tts", Description: "Free-tier S3 Pro testing endpoint"},
			{ID: "s2.1-pro", Name: "Fish S2.1 Pro", Kind: "tts", Description: "Expressive high-stability Fish TTS"},
			{ID: "drama-3", Name: "Fish Drama 3", Kind: "tts", Description: "Expressive storytelling & dramatic voice synthesis"},
			{ID: "s1", Name: "Fish S1 (OpenAudio)", Kind: "tts", Description: "OpenAudio S1 expressive multilingual TTS"},
			{ID: "speech-1.6", Name: "Fish Speech 1.6", Kind: "tts", Description: "Classic multilingual Fish Speech 1.6"},
			{ID: "speech-1.5", Name: "Fish Speech 1.5", Kind: "tts", Description: "Classic Fish Speech 1.5"},
		},
		STTModels: []ModelPreset{
			{ID: "transcribe-2-pro", Name: "Fish Transcribe 2 Pro", Kind: "stt", Description: "High-accuracy multilingual Fish ASR"},
		},
		Voices: []VoicePreset{
			{ID: "", Name: "Default Model Voice", Description: "Let Fish Audio choose the default voice"},
			{ID: "802e3bc2b27e49c2995d23ef70e6ac89", Name: "Energetic Male", Description: "Public Fish Voice Library preset"},
			{ID: "933563129e564b19a115bedd57b7406a", Name: "Sarah (Clear Female)", Description: "Public Fish Voice Library preset"},
			{ID: "7f92f8afb8ec43bf81429cc1c9199cb1", Name: "AD Narrator", Description: "Warm narration voice preset"},
		},
		OutputFormats: []string{"mp3", "wav", "opus", "pcm"},
		Notes:         "Passes model in the HTTP 'model' header and voice as 'reference_id' (paste any Fish Voice Library ID or leave blank for default).",
		DocsURL:       "https://docs.fish.audio/api-reference/endpoint/openapi-v1/text-to-speech",
	}
}

func (fishAdaptor) ModelsPath() string { return "" }

func (fishAdaptor) ChatPath(model string) (string, error) {
	return "", pluginabi.NewError("not_supported", "Fish Audio only supports TTS and ASR", http.StatusNotImplemented)
}

func (fishAdaptor) PrepareChat(payload []byte, model string) ([]byte, error) {
	return nil, pluginabi.NewError("not_supported", "Fish Audio only supports TTS and ASR", http.StatusNotImplemented)
}

func (fishAdaptor) ImagePath(model string, edits bool) (string, error) {
	return "", pluginabi.NewError("not_supported", "Fish Audio does not offer image generation", http.StatusNotImplemented)
}

func (fishAdaptor) PrepareImage(payload []byte, model, contentType string, stream bool) ([]byte, string, error) {
	return nil, "", pluginabi.NewError("not_supported", "Fish Audio does not offer image generation", http.StatusNotImplemented)
}

func (fishAdaptor) SpeechPath(model string) (string, error) { return "/v1/tts", nil }

func (fishAdaptor) TranscriptionsPath(model string) (string, error) { return "/v1/asr", nil }

func (a fishAdaptor) PrepareSpeech(payload []byte, model string) ([]byte, error) {
	plan, err := a.BuildSpeechRequest(credential{}, payload, model)
	if err != nil {
		return nil, err
	}
	return plan.Body, nil
}

func (fishAdaptor) BuildSpeechRequest(c credential, payload []byte, model string) (SpeechPlan, error) {
	in, err := parseSpeechInput(payload)
	if err != nil {
		return SpeechPlan{}, err
	}
	selectedModel := firstNonEmpty(stripModelPrefix(model), in.Model, c.SpeechModel, "s3-pro")
	format := firstNonEmpty(in.Format, "mp3")
	switch format {
	case "mp3", "wav", "opus", "pcm":
	default:
		format = "mp3"
	}
	doc := map[string]any{
		"text":   in.Text,
		"format": format,
	}
	voice := firstNonEmpty(in.Voice, c.DefaultVoice)
	// Ignore generic OpenAI/Grok placeholder names unless the user supplied a
	// real Fish reference_id (32-char hex or custom id).
	if voice != "" && !isGenericVoicePlaceholder(voice) {
		doc["reference_id"] = voice
	}
	if in.Speed != nil && *in.Speed > 0 {
		doc["prosody"] = map[string]any{"speed": *in.Speed}
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return SpeechPlan{}, pluginabi.NewError("invalid_request", "cannot encode Fish Audio TTS request", 400)
	}
	return SpeechPlan{
		Path:        "/v1/tts",
		Headers:     map[string]string{"model": selectedModel},
		Body:        body,
		ContentType: "application/json",
	}, nil
}

func (fishAdaptor) BuildTranscriptionRequest(c credential, rawBody []byte, contentType, model string) (TranscriptionPlan, error) {
	upload, err := extractMultipartAudio(rawBody, contentType)
	if err != nil {
		return TranscriptionPlan{}, err
	}
	selectedModel := firstNonEmpty(stripModelPrefix(model), upload.Fields["model"], c.STTModel, "transcribe-2-pro")
	fields := map[string]string{}
	if lang := strings.TrimSpace(upload.Fields["language"]); lang != "" {
		fields["language"] = lang
	}
	body, outType, err := buildMultipartAudio("audio", upload, fields)
	if err != nil {
		return TranscriptionPlan{}, err
	}
	return TranscriptionPlan{
		Path:        "/v1/asr",
		Headers:     map[string]string{"model": selectedModel},
		Body:        body,
		ContentType: outType,
	}, nil
}

func (fishAdaptor) ClassifyModel(id string) string { return modelTypeAudio }

func (fishAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "s3-pro", Name: "Fish Audio S3 Pro", Type: modelTypeAudio},
		{ID: "s2.1-pro", Name: "Fish Audio S2.1 Pro", Type: modelTypeAudio},
		{ID: "drama-3", Name: "Fish Audio Drama 3", Type: modelTypeAudio},
		{ID: "s1", Name: "Fish Audio S1", Type: modelTypeAudio},
		{ID: "speech-1.6", Name: "Fish Speech 1.6", Type: modelTypeAudio},
		{ID: "transcribe-2-pro", Name: "Fish Transcribe 2 Pro", Type: modelTypeAudio},
	}
}

func (fishAdaptor) ClaimableSpeechSeeds() []modelSeed {
	return openAIAdaptor{}.ClaimableSpeechSeeds()
}

func (fishAdaptor) HTTPEndpoints() []string {
	return []string{"/v1/tts", "/v1/asr", "/model"}
}

func isGenericVoicePlaceholder(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "alloy", "ash", "ballad", "coral", "echo", "fable", "onyx", "nova", "sage", "shimmer", "verse",
		"ara", "orion", "luna", "celeste", "rex", "sal", "leo", "eve", "iris", "aurora", "lumen", "default":
		return true
	}
	return false
}
