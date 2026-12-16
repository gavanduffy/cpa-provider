package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
)

// deepgramAdaptor serves Deepgram Aura/Aura-2 TTS (/v1/speak) and Nova-3/Nova-2
// STT (/v1/listen). Deepgram authenticates with "Authorization: Token <key>".
// /v1/listen accepts raw audio bytes and returns nested channel transcripts,
// which this adaptor normalizes to OpenAI's {"text": "..."} shape.
type deepgramAdaptor struct {
	openAIAdaptor
}

func init() { RegisterAdaptor(deepgramAdaptor{}) }

func (deepgramAdaptor) ID() string          { return "deepgram" }
func (deepgramAdaptor) DisplayName() string { return "Deepgram" }

func (deepgramAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "deepgram",
		DisplayName:     "Deepgram (Aura-2 TTS & Nova-3 STT)",
		Category:        "speech",
		DefaultBaseURL:  "https://api.deepgram.com",
		AuthHeader:      "Authorization: Token <key>",
		AuthHint:        "Deepgram API key from console.deepgram.com",
		DefaultTTSModel: "aura-2-thalia-en",
		DefaultSTTModel: "nova-3",
		DefaultVoice:    "aura-2-thalia-en",
		Capabilities:    ProviderCapabilities{Chat: false, Images: false, TTS: true, STT: true, Discovery: false},
		TTSModels: []ModelPreset{
			{ID: "aura-2-thalia-en", Name: "Aura-2 Thalia (EN)", Kind: "tts", Description: "Clear, energetic female voice"},
			{ID: "aura-2-andromeda-en", Name: "Aura-2 Andromeda (EN)", Kind: "tts", Description: "Warm, expressive female voice"},
			{ID: "aura-2-apollo-en", Name: "Aura-2 Apollo (EN)", Kind: "tts", Description: "Confident, natural male voice"},
			{ID: "aura-2-athena-en", Name: "Aura-2 Athena (EN)", Kind: "tts", Description: "Calm, professional female voice"},
			{ID: "aura-2-orion-en", Name: "Aura-2 Orion (EN)", Kind: "tts", Description: "Deep, steady male voice"},
			{ID: "aura-2-luna-en", Name: "Aura-2 Luna (EN)", Kind: "tts", Description: "Friendly conversational female voice"},
			{ID: "aura-asteria-en", Name: "Aura 1 Asteria (EN)", Kind: "tts", Description: "Classic Deepgram Aura voice"},
		},
		STTModels: []ModelPreset{
			{ID: "nova-3", Name: "Nova-3", Kind: "stt", Description: "Deepgram's highest-accuracy multilingual STT"},
			{ID: "nova-3-medical", Name: "Nova-3 Medical", Kind: "stt", Description: "Medical terminology optimized STT"},
			{ID: "nova-2", Name: "Nova-2", Kind: "stt", Description: "Fast, accurate general-purpose STT"},
			{ID: "nova-2-meeting", Name: "Nova-2 Meeting", Kind: "stt", Description: "Multi-speaker conference & meeting STT"},
			{ID: "whisper-large", Name: "Deepgram Whisper Large", Kind: "stt", Description: "Managed Whisper Large on Deepgram"},
		},
		Voices: []VoicePreset{
			{ID: "aura-2-thalia-en", Name: "Thalia (Aura-2)"},
			{ID: "aura-2-andromeda-en", Name: "Andromeda (Aura-2)"},
			{ID: "aura-2-apollo-en", Name: "Apollo (Aura-2)"},
			{ID: "aura-2-athena-en", Name: "Athena (Aura-2)"},
			{ID: "aura-2-orion-en", Name: "Orion (Aura-2)"},
			{ID: "aura-2-luna-en", Name: "Luna (Aura-2)"},
		},
		OutputFormats: []string{"mp3", "wav", "opus", "flac", "aac"},
		Notes:         "Uses Authorization: Token <key>. Automatically extracts raw audio for /v1/listen and normalizes responses to OpenAI {text} JSON.",
		DocsURL:       "https://developers.deepgram.com/reference/speech-to-text/listen-pre-recorded",
	}
}

func (deepgramAdaptor) Headers(c credential) map[string]string {
	return map[string]string{
		"Authorization": "Token " + c.APIKey,
		"User-Agent":    "openextra-cpa-plugin/" + pluginVersion,
	}
}

func (deepgramAdaptor) ModelsPath() string { return "" }

func (deepgramAdaptor) ChatPath(model string) (string, error) {
	return "", pluginabi.NewError("not_supported", "Deepgram only supports TTS and STT", http.StatusNotImplemented)
}

func (deepgramAdaptor) PrepareChat(payload []byte, model string) ([]byte, error) {
	return nil, pluginabi.NewError("not_supported", "Deepgram only supports TTS and STT", http.StatusNotImplemented)
}

func (deepgramAdaptor) ImagePath(model string, edits bool) (string, error) {
	return "", pluginabi.NewError("not_supported", "Deepgram does not offer image generation", http.StatusNotImplemented)
}

func (deepgramAdaptor) PrepareImage(payload []byte, model, contentType string, stream bool) ([]byte, string, error) {
	return nil, "", pluginabi.NewError("not_supported", "Deepgram does not offer image generation", http.StatusNotImplemented)
}

func (deepgramAdaptor) SpeechPath(model string) (string, error) {
	return "/v1/speak?model=" + url.QueryEscape(firstNonEmpty(stripModelPrefix(model), "aura-2-thalia-en")), nil
}

func (a deepgramAdaptor) PrepareSpeech(payload []byte, model string) ([]byte, error) {
	plan, err := a.BuildSpeechRequest(credential{}, payload, model)
	if err != nil {
		return nil, err
	}
	return plan.Body, nil
}

func (deepgramAdaptor) BuildSpeechRequest(c credential, payload []byte, model string) (SpeechPlan, error) {
	in, err := parseSpeechInput(payload)
	if err != nil {
		return SpeechPlan{}, err
	}
	// Deepgram Aura encodes the voice inside the model name (e.g. aura-2-thalia-en).
	selectedModel := firstNonEmpty(stripModelPrefix(model), in.Model, c.SpeechModel, "aura-2-thalia-en")
	if strings.HasPrefix(strings.ToLower(in.Voice), "aura-") {
		selectedModel = in.Voice
	}
	q := url.Values{}
	q.Set("model", selectedModel)
	switch in.Format {
	case "wav":
		q.Set("container", "wav")
		q.Set("encoding", "linear16")
	case "opus":
		q.Set("container", "ogg")
		q.Set("encoding", "opus")
	case "flac":
		q.Set("encoding", "flac")
	case "aac":
		q.Set("encoding", "aac")
	default:
		q.Set("encoding", "mp3")
	}
	body, err := json.Marshal(map[string]any{"text": in.Text})
	if err != nil {
		return SpeechPlan{}, pluginabi.NewError("invalid_request", "cannot encode Deepgram TTS request", 400)
	}
	return SpeechPlan{
		Path:        "/v1/speak?" + q.Encode(),
		Body:        body,
		ContentType: "application/json",
	}, nil
}

func (deepgramAdaptor) TranscriptionsPath(model string) (string, error) {
	return "/v1/listen?model=" + url.QueryEscape(firstNonEmpty(stripModelPrefix(model), "nova-3")) + "&smart_format=true", nil
}

func (deepgramAdaptor) BuildTranscriptionRequest(c credential, rawBody []byte, contentType, model string) (TranscriptionPlan, error) {
	upload, err := extractMultipartAudio(rawBody, contentType)
	if err != nil {
		return TranscriptionPlan{}, err
	}
	selectedModel := firstNonEmpty(stripModelPrefix(model), upload.Fields["model"], c.STTModel, "nova-3")
	q := url.Values{}
	q.Set("model", selectedModel)
	q.Set("smart_format", "true")
	if lang := strings.TrimSpace(upload.Fields["language"]); lang != "" {
		q.Set("language", lang)
	}
	return TranscriptionPlan{
		Path:        "/v1/listen?" + q.Encode(),
		Body:        upload.Data,
		ContentType: firstNonEmpty(upload.ContentType, "audio/mpeg"),
	}, nil
}

func (deepgramAdaptor) NormalizeTranscriptionResponse(body []byte) []byte {
	var dg struct {
		Results struct {
			Channels []struct {
				Alternatives []struct {
					Transcript string  `json:"transcript"`
					Confidence float64 `json:"confidence"`
				} `json:"alternatives"`
			} `json:"channels"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &dg); err != nil {
		return body
	}
	text := ""
	if len(dg.Results.Channels) > 0 && len(dg.Results.Channels[0].Alternatives) > 0 {
		text = dg.Results.Channels[0].Alternatives[0].Transcript
	}
	var raw json.RawMessage
	if json.Valid(body) {
		raw = body
	}
	out, err := json.Marshal(map[string]any{
		"text":     text,
		"deepgram": raw,
	})
	if err != nil {
		return body
	}
	return out
}

func (deepgramAdaptor) ClassifyModel(id string) string { return modelTypeAudio }

func (deepgramAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "aura-2-thalia-en", Name: "Deepgram Aura-2 Thalia", Type: modelTypeAudio},
		{ID: "aura-2-apollo-en", Name: "Deepgram Aura-2 Apollo", Type: modelTypeAudio},
		{ID: "nova-3", Name: "Deepgram Nova-3", Type: modelTypeAudio},
		{ID: "nova-2", Name: "Deepgram Nova-2", Type: modelTypeAudio},
	}
}

func (deepgramAdaptor) ClaimableSpeechSeeds() []modelSeed {
	return openAIAdaptor{}.ClaimableSpeechSeeds()
}

func (deepgramAdaptor) HTTPEndpoints() []string {
	return []string{"/v1/speak", "/v1/listen"}
}
