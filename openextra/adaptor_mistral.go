package main

import (
	"net/http"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
)

func lowerBase(id string) string {
	base := strings.ToLower(strings.TrimSpace(id))
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = strings.TrimSpace(base[i+1:])
	}
	return base
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if sub != "" && strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// mistralAdaptor serves Mistral AI's La Plateforme API. Chat, transcription
// and speech endpoints are OpenAI-compatible out of the box, so this adaptor
// reuses the OpenAI wire logic and only overrides identity, model knowledge
// and the endpoints Mistral does not offer (image generation).
type mistralAdaptor struct {
	openAIAdaptor
}

func init() { RegisterAdaptor(mistralAdaptor{}) }

func (mistralAdaptor) ID() string          { return "mistral" }
func (mistralAdaptor) DisplayName() string { return "Mistral AI" }

func (mistralAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "mistral",
		DisplayName:     "Mistral AI",
		Category:        "multimodal",
		DefaultBaseURL:  "https://api.mistral.ai",
		AuthHeader:      "Authorization: Bearer <key>",
		AuthHint:        "Mistral La Plateforme API key",
		DefaultTTSModel: "voxtral-mini-latest",
		DefaultSTTModel: "voxtral-mini-transcribe-2507",
		DefaultVoice:    "alloy",
		Capabilities:    ProviderCapabilities{Chat: true, Images: false, TTS: true, STT: true, Discovery: true},
		TTSModels: []ModelPreset{
			{ID: "voxtral-mini-latest", Name: "Voxtral Mini", Kind: "tts", Description: "Mistral voice synthesis"},
		},
		STTModels: []ModelPreset{
			{ID: "voxtral-mini-transcribe-2507", Name: "Voxtral Mini Transcribe", Kind: "stt", Description: "Fast multilingual Mistral transcription"},
			{ID: "voxtral-small-latest", Name: "Voxtral Small", Kind: "stt", Description: "High-accuracy Voxtral audio understanding & STT"},
			{ID: "voxtral-mini-latest", Name: "Voxtral Mini", Kind: "stt", Description: "Compact Voxtral STT model"},
		},
		Voices: []VoicePreset{
			{ID: "alloy", Name: "Alloy"}, {ID: "nova", Name: "Nova"}, {ID: "shimmer", Name: "Shimmer"},
		},
		OutputFormats: []string{"mp3", "wav", "flac", "opus"},
		Notes:         "Serves Mistral chat, Voxtral transcription, and speech. Image generation is not supported by Mistral.",
		DocsURL:       "https://docs.mistral.ai/",
	}
}

func (a mistralAdaptor) ImagePath(model string, edits bool) (string, error) {
	return "", pluginabi.NewError("not_supported", "Mistral does not offer image generation; use an openai or azure credential", http.StatusNotImplemented)
}

func (a mistralAdaptor) PrepareImage(payload []byte, model, contentType string, stream bool) ([]byte, string, error) {
	return nil, "", pluginabi.NewError("not_supported", "Mistral does not offer image generation; use an openai or azure credential", http.StatusNotImplemented)
}

func (mistralAdaptor) ClassifyModel(id string) string {
	return classifyMistralModel(id)
}

// classifyMistralModel maps Mistral model ids onto registry types. Voxtral
// transcription models and Mistral TTS voices are audio; everything else
// (chat, magistral reasoning, embeddings, moderation, OCR) is chat-typed so
// it stays listed and addressable through the executor.
func classifyMistralModel(id string) string {
	lower := lowerBase(id)
	if containsAny(lower, []string{"voxtral", "tts", "voice"}) {
		return modelTypeAudio
	}
	return classifyOpenAIModel(id)
}

func (mistralAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "mistral-large-latest", Name: "Mistral Large", Type: modelTypeChat},
		{ID: "mistral-medium-latest", Name: "Mistral Medium", Type: modelTypeChat},
		{ID: "magistral-medium-latest", Name: "Magistral Medium", Type: modelTypeChat},
		{ID: "codestral-latest", Name: "Codestral", Type: modelTypeChat},
		{ID: "voxtral-small-latest", Name: "Voxtral Small", Type: modelTypeAudio},
	}
}

func (mistralAdaptor) ClaimableSpeechSeeds() []modelSeed {
	// CPA's /v1/audio/speech route only accepts the generic speech names,
	// so claiming them and forwarding to the configured speech_model (set
	// it to Mistral's TTS model) is how Mistral voices are reached.
	return openAIAdaptor{}.ClaimableSpeechSeeds()
}

func (mistralAdaptor) HTTPEndpoints() []string {
	return []string{
		"/v1/chat/completions",
		"/v1/completions",
		"/v1/models",
		"/v1/audio/speech",
		"/v1/audio/transcriptions",
		"/v1/embeddings",
	}
}
