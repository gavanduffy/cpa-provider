package main

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
)

// geminiAdaptor serves Google Gemini's native TTS (gemini-2.5-flash-preview-tts,
// gemini-2.5-pro-preview-tts), native audio transcription (gemini-2.5-flash,
// gemini-2.5-pro, gemini-2.5-flash-lite), and OpenAI-compatible chat/models
// endpoints under https://generativelanguage.googleapis.com.
type geminiAdaptor struct {
	openAIAdaptor
}

func init() { RegisterAdaptor(geminiAdaptor{}) }

func (geminiAdaptor) ID() string          { return "gemini" }
func (geminiAdaptor) DisplayName() string { return "Google Gemini" }

var geminiVoiceAliases = map[string]string{
	"alloy":   "Kore",
	"nova":    "Aoede",
	"shimmer": "Leda",
	"echo":    "Puck",
	"onyx":    "Charon",
	"fable":   "Fenrir",
	"sage":    "Zephyr",
	"verse":   "Orus",
	"ara":     "Kore",
	"eve":     "Aoede",
	"rex":     "Puck",
	"leo":     "Charon",
}

func (geminiAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "gemini",
		DisplayName:     "Google Gemini (Gemini 2.5 TTS & Audio STT)",
		Category:        "multimodal",
		DefaultBaseURL:  "https://generativelanguage.googleapis.com",
		AuthHeader:      "x-goog-api-key: <key>",
		AuthHint:        "Gemini API key from aistudio.google.com (AIza...)",
		DefaultTTSModel: "gemini-2.5-flash-preview-tts",
		DefaultSTTModel: "gemini-2.5-flash",
		DefaultVoice:    "Kore",
		Capabilities:    ProviderCapabilities{Chat: true, Images: false, TTS: true, STT: true, Discovery: true},
		TTSModels: []ModelPreset{
			{ID: "gemini-2.5-flash-preview-tts", Name: "Gemini 2.5 Flash TTS", Kind: "tts", Description: "Fast, expressive controllable neural TTS (30 voices)"},
			{ID: "gemini-2.5-pro-preview-tts", Name: "Gemini 2.5 Pro TTS", Kind: "tts", Description: "Highest-fidelity Gemini 2.5 speech synthesis"},
		},
		STTModels: []ModelPreset{
			{ID: "gemini-2.5-flash", Name: "Gemini 2.5 Flash (STT)", Kind: "stt", Description: "Fast multilingual audio transcription & understanding"},
			{ID: "gemini-2.5-pro", Name: "Gemini 2.5 Pro (STT)", Kind: "stt", Description: "Highest-accuracy multilingual audio transcription"},
			{ID: "gemini-2.5-flash-lite", Name: "Gemini 2.5 Flash Lite (STT)", Kind: "stt", Description: "Low-cost high-throughput audio transcription"},
		},
		Voices: []VoicePreset{
			{ID: "Kore", Name: "Kore", Description: "Firm, clear"},
			{ID: "Puck", Name: "Puck", Description: "Upbeat, lively"},
			{ID: "Charon", Name: "Charon", Description: "Informative, deep"},
			{ID: "Fenrir", Name: "Fenrir", Description: "Excitable, expressive"},
			{ID: "Aoede", Name: "Aoede", Description: "Breezy, natural"},
			{ID: "Leda", Name: "Leda", Description: "Youthful, bright"},
			{ID: "Orus", Name: "Orus", Description: "Firm, grounded"},
			{ID: "Zephyr", Name: "Zephyr", Description: "Bright, friendly"},
			{ID: "Sulafat", Name: "Sulafat", Description: "Warm, engaging"},
		},
		OutputFormats: []string{"wav"},
		Notes:         "Uses x-goog-api-key on native /v1beta/models/{model}:generateContent for TTS (auto-wraps PCM16 24kHz into WAV) and STT, plus /v1beta/openai/chat/completions for chat.",
		DocsURL:       "https://ai.google.dev/gemini-api/docs/speech-generation",
	}
}

func (geminiAdaptor) Headers(c credential) map[string]string {
	return map[string]string{
		"x-goog-api-key": c.APIKey,
		"User-Agent":     "openextra-cpa-plugin/" + pluginVersion,
	}
}

func (geminiAdaptor) ModelsPath() string { return "/v1beta/openai/models" }

func (geminiAdaptor) ChatPath(model string) (string, error) {
	return "/v1beta/openai/chat/completions", nil
}

func (geminiAdaptor) ImagePath(model string, edits bool) (string, error) {
	return "", pluginabi.NewError("not_supported", "Use Gemini generateContent or OpenAI-compatible image models for image generation", http.StatusNotImplemented)
}

func (geminiAdaptor) PrepareImage(payload []byte, model, contentType string, stream bool) ([]byte, string, error) {
	return nil, "", pluginabi.NewError("not_supported", "Use Gemini generateContent or OpenAI-compatible image models for image generation", http.StatusNotImplemented)
}

func geminiGenerateContentPath(model string) (string, error) {
	name := stripModelPrefix(model)
	name = strings.TrimPrefix(name, "models/")
	if name == "" || strings.ContainsAny(name, "/?#\r\n\t ") {
		return "", pluginabi.NewError("invalid_request", "invalid Gemini model name", 400)
	}
	return "/v1beta/models/" + url.PathEscape(name) + ":generateContent", nil
}

func (geminiAdaptor) SpeechPath(model string) (string, error) {
	return geminiGenerateContentPath(firstNonEmpty(model, "gemini-2.5-flash-preview-tts"))
}

func (a geminiAdaptor) PrepareSpeech(payload []byte, model string) ([]byte, error) {
	plan, err := a.BuildSpeechRequest(credential{}, payload, model)
	if err != nil {
		return nil, err
	}
	return plan.Body, nil
}

func (geminiAdaptor) BuildSpeechRequest(c credential, payload []byte, model string) (SpeechPlan, error) {
	in, err := parseSpeechInput(payload)
	if err != nil {
		return SpeechPlan{}, err
	}
	selectedModel := firstNonEmpty(stripModelPrefix(model), in.Model, c.SpeechModel, "gemini-2.5-flash-preview-tts")
	path, err := geminiGenerateContentPath(selectedModel)
	if err != nil {
		return SpeechPlan{}, err
	}
	voice := firstNonEmpty(in.Voice, c.DefaultVoice, "Kore")
	if mapped, ok := geminiVoiceAliases[strings.ToLower(voice)]; ok {
		voice = mapped
	}
	promptText := in.Text
	if in.Instructions != "" {
		promptText = in.Instructions + ": " + in.Text
	}
	doc := map[string]any{
		"contents": []map[string]any{
			{"parts": []map[string]any{{"text": promptText}}},
		},
		"generationConfig": map[string]any{
			"responseModalities": []string{"AUDIO"},
			"speechConfig": map[string]any{
				"voiceConfig": map[string]any{
					"prebuiltVoiceConfig": map[string]any{
						"voiceName": voice,
					},
				},
			},
		},
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return SpeechPlan{}, pluginabi.NewError("invalid_request", "cannot encode Gemini TTS request", 400)
	}
	return SpeechPlan{
		Path:        path,
		Body:        body,
		ContentType: "application/json",
	}, nil
}

// NormalizeSpeechResponse extracts inlineData audio from Gemini's
// generateContent JSON response and wraps raw PCM16 into a playable WAV file.
func (geminiAdaptor) NormalizeSpeechResponse(body []byte, contentType string) ([]byte, string, error) {
	var resp struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					InlineData *struct {
						MIMEType string `json:"mimeType"`
						Data     string `json:"data"`
					} `json:"inlineData"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, "", pluginabi.NewError("upstream_error", "invalid Gemini TTS response JSON", http.StatusBadGateway)
	}
	for _, cand := range resp.Candidates {
		for _, part := range cand.Content.Parts {
			if part.InlineData == nil || strings.TrimSpace(part.InlineData.Data) == "" {
				continue
			}
			rawAudio, err := base64.StdEncoding.DecodeString(part.InlineData.Data)
			if err != nil || len(rawAudio) == 0 {
				return nil, "", pluginabi.NewError("upstream_error", "Gemini returned invalid base64 audio", http.StatusBadGateway)
			}
			mimeType := strings.ToLower(strings.TrimSpace(part.InlineData.MIMEType))
			if mimeType == "" || strings.Contains(mimeType, "pcm") || strings.Contains(mimeType, "l16") {
				rate := parsePCMSampleRate(mimeType, 24000)
				return wrapPCM16WAV(rawAudio, rate), "audio/wav", nil
			}
			return rawAudio, mimeType, nil
		}
	}
	return nil, "", pluginabi.NewError("upstream_error", "Gemini TTS response contained no audio data", http.StatusBadGateway)
}

func parsePCMSampleRate(mimeType string, fallback int) int {
	for _, seg := range strings.Split(mimeType, ";") {
		seg = strings.TrimSpace(seg)
		if strings.HasPrefix(seg, "rate=") {
			if n, err := strconv.Atoi(strings.TrimPrefix(seg, "rate=")); err == nil && n >= 8000 && n <= 96000 {
				return n
			}
		}
	}
	return fallback
}

func wrapPCM16WAV(pcm []byte, sampleRate int) []byte {
	out := make([]byte, 44+len(pcm))
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(36+len(pcm)))
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(out[22:24], 1) // mono
	binary.LittleEndian.PutUint32(out[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(out[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(out[32:34], 2)
	binary.LittleEndian.PutUint16(out[34:36], 16)
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], uint32(len(pcm)))
	copy(out[44:], pcm)
	return out
}

func (geminiAdaptor) TranscriptionsPath(model string) (string, error) {
	return geminiGenerateContentPath(firstNonEmpty(model, "gemini-2.5-flash"))
}

func (geminiAdaptor) BuildTranscriptionRequest(c credential, rawBody []byte, contentType, model string) (TranscriptionPlan, error) {
	upload, err := extractMultipartAudio(rawBody, contentType)
	if err != nil {
		return TranscriptionPlan{}, err
	}
	selectedModel := firstNonEmpty(stripModelPrefix(model), upload.Fields["model"], c.STTModel, "gemini-2.5-flash")
	path, err := geminiGenerateContentPath(selectedModel)
	if err != nil {
		return TranscriptionPlan{}, err
	}
	instruction := "Generate a verbatim transcript of the speech in this audio. Output only the transcript text with no commentary."
	if lang := strings.TrimSpace(upload.Fields["language"]); lang != "" {
		instruction += " Language hint: " + lang + "."
	}
	if prompt := strings.TrimSpace(upload.Fields["prompt"]); prompt != "" {
		instruction += " Context hint: " + prompt
	}
	doc := map[string]any{
		"contents": []map[string]any{
			{
				"parts": []map[string]any{
					{"text": instruction},
					{
						"inlineData": map[string]any{
							"mimeType": firstNonEmpty(upload.ContentType, "audio/mpeg"),
							"data":     base64.StdEncoding.EncodeToString(upload.Data),
						},
					},
				},
			},
		},
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return TranscriptionPlan{}, pluginabi.NewError("invalid_request", "cannot encode Gemini STT request", 400)
	}
	return TranscriptionPlan{
		Path:        path,
		Body:        body,
		ContentType: "application/json",
	}, nil
}

func (geminiAdaptor) NormalizeTranscriptionResponse(body []byte) []byte {
	var resp struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return body
	}
	var parts []string
	for _, cand := range resp.Candidates {
		for _, p := range cand.Content.Parts {
			if t := strings.TrimSpace(p.Text); t != "" {
				parts = append(parts, t)
			}
		}
	}
	var raw json.RawMessage
	if json.Valid(body) {
		raw = body
	}
	out, err := json.Marshal(map[string]any{
		"text":   strings.Join(parts, "\n"),
		"gemini": raw,
	})
	if err != nil {
		return body
	}
	return out
}

func (geminiAdaptor) ClassifyModel(id string) string {
	lower := strings.ToLower(id)
	if containsAny(lower, []string{"-tts", "audio"}) {
		return modelTypeAudio
	}
	return classifyOpenAIModel(id)
}

func (geminiAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "gemini-2.5-flash-preview-tts", Name: "Gemini 2.5 Flash TTS", Type: modelTypeAudio},
		{ID: "gemini-2.5-pro-preview-tts", Name: "Gemini 2.5 Pro TTS", Type: modelTypeAudio},
		{ID: "gemini-2.5-flash", Name: "Gemini 2.5 Flash", Type: modelTypeChat},
		{ID: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", Type: modelTypeChat},
	}
}

func (geminiAdaptor) ClaimableSpeechSeeds() []modelSeed {
	return openAIAdaptor{}.ClaimableSpeechSeeds()
}

func (geminiAdaptor) HTTPEndpoints() []string {
	return []string{"/v1beta/openai/chat/completions", "/v1beta/openai/models", "/v1beta/models"}
}
