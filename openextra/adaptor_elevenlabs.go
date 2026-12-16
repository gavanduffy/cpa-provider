package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
)

// elevenLabsAdaptor serves ElevenLabs TTS (/v1/text-to-speech/{voice_id})
// and Scribe STT (/v1/speech-to-text) using the xi-api-key header.
type elevenLabsAdaptor struct {
	openAIAdaptor
}

func init() { RegisterAdaptor(elevenLabsAdaptor{}) }

func (elevenLabsAdaptor) ID() string          { return "elevenlabs" }
func (elevenLabsAdaptor) DisplayName() string { return "ElevenLabs" }

var elevenLabsVoiceAliases = map[string]string{
	"rachel": "21m00Tcm4TlvDq8ikWAM",
	"adam":   "pNInz6obpgDQGcFmaJgB",
	"bella":  "EXAVITQu4vr4xnSDxMaL",
	"antoni": "ErXwobaYiN019PkySvjV",
	"elli":   "MF3mGyEYCl7XYWbV9V6O",
	"josh":   "TxGEqnHWrfWFTfGW9XjX",
	"arnold": "VR6AewLTigWG4xSOukaG",
	"sam":    "yoZ06aMxZJJ28mfd3POQ",
	"george": "JBFqnCBsd6RMkjVDRZzb",
	"aria":   "9BWtsMINqrJLrRacOk9x",
	"sarah":  "EXAVITQu4vr4xnSDxMaL",
	// Map generic OpenAI/Grok defaults cleanly to Rachel/Adam.
	"alloy": "21m00Tcm4TlvDq8ikWAM",
	"nova":  "EXAVITQu4vr4xnSDxMaL",
	"onyx":  "pNInz6obpgDQGcFmaJgB",
	"ara":   "21m00Tcm4TlvDq8ikWAM",
	"eve":   "EXAVITQu4vr4xnSDxMaL",
}

func (elevenLabsAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "elevenlabs",
		DisplayName:     "ElevenLabs (TTS & Scribe STT)",
		Category:        "speech",
		DefaultBaseURL:  "https://api.elevenlabs.io",
		AuthHeader:      "xi-api-key: <key>",
		AuthHint:        "ElevenLabs API key (sk_...)",
		DefaultTTSModel: "eleven_multilingual_v2",
		DefaultSTTModel: "scribe_v2",
		DefaultVoice:    "21m00Tcm4TlvDq8ikWAM",
		Capabilities:    ProviderCapabilities{Chat: false, Images: false, TTS: true, STT: true, Discovery: true},
		TTSModels: []ModelPreset{
			{ID: "eleven_v3", Name: "Eleven v3", Kind: "tts", Description: "Most expressive ElevenLabs speech model"},
			{ID: "eleven_multilingual_v2", Name: "Eleven Multilingual v2", Kind: "tts", Description: "Rich lifelike speech across 29 languages"},
			{ID: "eleven_turbo_v2_5", Name: "Eleven Turbo v2.5", Kind: "tts", Description: "Low-latency high-quality synthesis"},
			{ID: "eleven_flash_v2_5", Name: "Eleven Flash v2.5", Kind: "tts", Description: "Ultra-low latency (~75ms) TTS"},
		},
		STTModels: []ModelPreset{
			{ID: "scribe_v2", Name: "Scribe v2", Kind: "stt", Description: "State-of-the-art ElevenLabs transcription (99 languages)"},
			{ID: "scribe_v1", Name: "Scribe v1", Kind: "stt", Description: "Accurate multilingual transcription with diarization"},
			{ID: "scribe_v1_experimental", Name: "Scribe v1 Experimental", Kind: "stt", Description: "Experimental Scribe STT features"},
		},
		Voices: []VoicePreset{
			{ID: "21m00Tcm4TlvDq8ikWAM", Name: "Rachel", Description: "Calm, clear American female"},
			{ID: "pNInz6obpgDQGcFmaJgB", Name: "Adam", Description: "Deep narrative male"},
			{ID: "EXAVITQu4vr4xnSDxMaL", Name: "Sarah / Bella", Description: "Warm, soft female"},
			{ID: "JBFqnCBsd6RMkjVDRZzb", Name: "George", Description: "Warm British male"},
			{ID: "9BWtsMINqrJLrRacOk9x", Name: "Aria", Description: "Expressive conversational female"},
			{ID: "TxGEqnHWrfWFTfGW9XjX", Name: "Josh", Description: "Young deep American male"},
		},
		OutputFormats: []string{"mp3", "pcm", "opus", "ulaw"},
		Notes:         "Accepts voice names (rachel, adam, george, aria...) or raw ElevenLabs voice IDs. Scribe STT maps multipart 'file' + 'model_id'.",
		DocsURL:       "https://elevenlabs.io/docs/api-reference/text-to-speech/convert",
	}
}

func (elevenLabsAdaptor) Headers(c credential) map[string]string {
	return map[string]string{
		"xi-api-key": c.APIKey,
		"User-Agent": "openextra-cpa-plugin/" + pluginVersion,
	}
}

func (elevenLabsAdaptor) ModelsPath() string { return "/v1/models" }

func (elevenLabsAdaptor) ChatPath(model string) (string, error) {
	return "", pluginabi.NewError("not_supported", "ElevenLabs only supports TTS and STT", http.StatusNotImplemented)
}

func (elevenLabsAdaptor) PrepareChat(payload []byte, model string) ([]byte, error) {
	return nil, pluginabi.NewError("not_supported", "ElevenLabs only supports TTS and STT", http.StatusNotImplemented)
}

func (elevenLabsAdaptor) ImagePath(model string, edits bool) (string, error) {
	return "", pluginabi.NewError("not_supported", "ElevenLabs does not offer image generation", http.StatusNotImplemented)
}

func (elevenLabsAdaptor) PrepareImage(payload []byte, model, contentType string, stream bool) ([]byte, string, error) {
	return nil, "", pluginabi.NewError("not_supported", "ElevenLabs does not offer image generation", http.StatusNotImplemented)
}

func (elevenLabsAdaptor) SpeechPath(model string) (string, error) {
	return "/v1/text-to-speech/21m00Tcm4TlvDq8ikWAM", nil
}

func (a elevenLabsAdaptor) PrepareSpeech(payload []byte, model string) ([]byte, error) {
	plan, err := a.BuildSpeechRequest(credential{}, payload, model)
	if err != nil {
		return nil, err
	}
	return plan.Body, nil
}

func elevenLabsOutputFormat(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "pcm":
		return "pcm_24000"
	case "opus":
		return "opus_48000_128"
	case "ulaw", "mulaw":
		return "ulaw_8000"
	default:
		return "mp3_44100_128"
	}
}

func (elevenLabsAdaptor) BuildSpeechRequest(c credential, payload []byte, model string) (SpeechPlan, error) {
	in, err := parseSpeechInput(payload)
	if err != nil {
		return SpeechPlan{}, err
	}
	voice := firstNonEmpty(in.Voice, c.DefaultVoice, "21m00Tcm4TlvDq8ikWAM")
	if mapped, ok := elevenLabsVoiceAliases[strings.ToLower(voice)]; ok {
		voice = mapped
	}
	if strings.ContainsAny(voice, "/?#\r\n\t ") {
		return SpeechPlan{}, pluginabi.NewError("invalid_request", "invalid ElevenLabs voice_id", 400)
	}
	selectedModel := firstNonEmpty(stripModelPrefix(model), in.Model, c.SpeechModel, "eleven_multilingual_v2")
	doc := map[string]any{
		"text":     in.Text,
		"model_id": selectedModel,
	}
	if in.Speed != nil && *in.Speed > 0 {
		doc["voice_settings"] = map[string]any{"speed": *in.Speed}
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return SpeechPlan{}, pluginabi.NewError("invalid_request", "cannot encode ElevenLabs TTS request", 400)
	}
	path := "/v1/text-to-speech/" + url.PathEscape(voice) + "?output_format=" + url.QueryEscape(elevenLabsOutputFormat(in.Format))
	return SpeechPlan{
		Path:        path,
		Headers:     map[string]string{"Accept": "audio/mpeg"},
		Body:        body,
		ContentType: "application/json",
	}, nil
}

func (elevenLabsAdaptor) TranscriptionsPath(model string) (string, error) {
	return "/v1/speech-to-text", nil
}

func (elevenLabsAdaptor) BuildTranscriptionRequest(c credential, rawBody []byte, contentType, model string) (TranscriptionPlan, error) {
	upload, err := extractMultipartAudio(rawBody, contentType)
	if err != nil {
		return TranscriptionPlan{}, err
	}
	selectedModel := firstNonEmpty(stripModelPrefix(model), upload.Fields["model"], c.STTModel, "scribe_v2")
	fields := map[string]string{"model_id": selectedModel}
	if lang := strings.TrimSpace(upload.Fields["language"]); lang != "" {
		fields["language_code"] = lang
	}
	body, outType, err := buildMultipartAudio("file", upload, fields)
	if err != nil {
		return TranscriptionPlan{}, err
	}
	return TranscriptionPlan{
		Path:        "/v1/speech-to-text",
		Body:        body,
		ContentType: outType,
	}, nil
}

func (elevenLabsAdaptor) ClassifyModel(id string) string { return modelTypeAudio }

func (elevenLabsAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "eleven_v3", Name: "Eleven v3", Type: modelTypeAudio},
		{ID: "eleven_multilingual_v2", Name: "Eleven Multilingual v2", Type: modelTypeAudio},
		{ID: "eleven_turbo_v2_5", Name: "Eleven Turbo v2.5", Type: modelTypeAudio},
		{ID: "eleven_flash_v2_5", Name: "Eleven Flash v2.5", Type: modelTypeAudio},
		{ID: "scribe_v2", Name: "ElevenLabs Scribe v2", Type: modelTypeAudio},
		{ID: "scribe_v1", Name: "ElevenLabs Scribe v1", Type: modelTypeAudio},
	}
}

func (elevenLabsAdaptor) ClaimableSpeechSeeds() []modelSeed {
	return openAIAdaptor{}.ClaimableSpeechSeeds()
}

func (elevenLabsAdaptor) HTTPEndpoints() []string {
	return []string{"/v1/text-to-speech", "/v1/speech-to-text", "/v1/voices", "/v1/models"}
}
