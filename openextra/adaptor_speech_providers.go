package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
)

// ---------------------------------------------------------------------------
// Groq (Whisper Large v3 Turbo STT + PlayAI / Orpheus TTS)
// ---------------------------------------------------------------------------

type groqAdaptor struct {
	openAIAdaptor
}

func init() { RegisterAdaptor(groqAdaptor{}) }

func (groqAdaptor) ID() string          { return "groq" }
func (groqAdaptor) DisplayName() string { return "Groq" }

func (groqAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "groq",
		DisplayName:     "Groq (Ultra-Fast Whisper STT & Orpheus/PlayAI TTS)",
		Category:        "multimodal",
		DefaultBaseURL:  "https://api.groq.com/openai",
		AuthHeader:      "Authorization: Bearer <key>",
		AuthHint:        "Groq API key (gsk_...)",
		DefaultTTSModel: "canopylabs/orpheus-v1-english",
		DefaultSTTModel: "whisper-large-v3-turbo",
		DefaultVoice:    "autumn",
		Capabilities:    ProviderCapabilities{Chat: true, Images: false, TTS: true, STT: true, Discovery: true},
		TTSModels: []ModelPreset{
			{ID: "canopylabs/orpheus-v1-english", Name: "Orpheus v1 English", Kind: "tts", Description: "Expressive neural TTS on Groq LPU"},
			{ID: "canopylabs/orpheus-arabic-saudi", Name: "Orpheus Arabic Saudi", Kind: "tts", Description: "Arabic neural TTS on Groq"},
			{ID: "playai-tts", Name: "PlayAI TTS", Kind: "tts", Description: "Fast conversational PlayAI speech synthesis"},
			{ID: "playai-tts-arabic", Name: "PlayAI TTS Arabic", Kind: "tts", Description: "Arabic PlayAI speech synthesis"},
		},
		STTModels: []ModelPreset{
			{ID: "whisper-large-v3-turbo", Name: "Whisper Large v3 Turbo", Kind: "stt", Description: "Blazing-fast multilingual Whisper on Groq LPU"},
			{ID: "whisper-large-v3", Name: "Whisper Large v3", Kind: "stt", Description: "Maximum-accuracy multilingual Whisper on Groq"},
			{ID: "distil-whisper-large-v3-en", Name: "Distil-Whisper Large v3 (EN)", Kind: "stt", Description: "Ultra-fast English-only transcription"},
		},
		Voices: []VoicePreset{
			{ID: "autumn", Name: "Autumn (Orpheus)"},
			{ID: "diana", Name: "Diana (Orpheus)"},
			{ID: "hannah", Name: "Hannah (Orpheus)"},
			{ID: "austin", Name: "Austin (Orpheus)"},
			{ID: "daniel", Name: "Daniel (Orpheus)"},
			{ID: "troy", Name: "Troy (Orpheus)"},
			{ID: "Fritz-PlayAI", Name: "Fritz (PlayAI)"},
			{ID: "Celeste-PlayAI", Name: "Celeste (PlayAI)"},
		},
		OutputFormats: []string{"wav", "mp3"},
		Notes:         "Groq uses OpenAI-compatible paths under https://api.groq.com/openai/v1/audio/{speech,transcriptions}.",
		DocsURL:       "https://console.groq.com/docs/speech-to-text",
	}
}

func (groqAdaptor) ImagePath(model string, edits bool) (string, error) {
	return "", pluginabi.NewError("not_supported", "Groq does not offer image generation", http.StatusNotImplemented)
}

func (groqAdaptor) PrepareImage(payload []byte, model, contentType string, stream bool) ([]byte, string, error) {
	return nil, "", pluginabi.NewError("not_supported", "Groq does not offer image generation", http.StatusNotImplemented)
}

func (groqAdaptor) ClassifyModel(id string) string {
	lower := lowerBase(id)
	if containsAny(lower, []string{"whisper", "playai", "orpheus", "tts"}) {
		return modelTypeAudio
	}
	return classifyOpenAIModel(id)
}

func (groqAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "whisper-large-v3-turbo", Name: "Groq Whisper Large v3 Turbo", Type: modelTypeAudio},
		{ID: "whisper-large-v3", Name: "Groq Whisper Large v3", Type: modelTypeAudio},
		{ID: "canopylabs/orpheus-v1-english", Name: "Groq Orpheus v1 English", Type: modelTypeAudio},
		{ID: "playai-tts", Name: "Groq PlayAI TTS", Type: modelTypeAudio},
		{ID: "llama-3.3-70b-versatile", Name: "Llama 3.3 70B", Type: modelTypeChat},
	}
}

// ---------------------------------------------------------------------------
// xAI / Grok (Grok TTS + Grok Imagine + Chat)
// ---------------------------------------------------------------------------

type xaiAdaptor struct {
	openAIAdaptor
}

func init() { RegisterAdaptor(xaiAdaptor{}) }

func (xaiAdaptor) ID() string          { return "xai" }
func (xaiAdaptor) DisplayName() string { return "xAI / Grok" }

func (xaiAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "xai",
		DisplayName:     "xAI / Grok (Grok TTS & Imagine)",
		Category:        "multimodal",
		DefaultBaseURL:  "https://api.x.ai",
		AuthHeader:      "Authorization: Bearer <key>",
		AuthHint:        "xAI API key (xai-...)",
		DefaultTTSModel: "grok-tts",
		DefaultVoice:    "eve",
		Capabilities:    ProviderCapabilities{Chat: true, Images: true, TTS: true, STT: false, Discovery: true},
		TTSModels: []ModelPreset{
			{ID: "grok-tts", Name: "Grok TTS", Kind: "tts", Description: "xAI expressive Grok speech synthesis"},
			{ID: "grok-voice-tts-1.0", Name: "Grok Voice TTS 1.0", Kind: "tts", Description: "Grok Voice TTS 1.0"},
		},
		Voices: []VoicePreset{
			{ID: "eve", Name: "Eve"}, {ID: "ara", Name: "Ara"}, {ID: "rex", Name: "Rex"},
			{ID: "sal", Name: "Sal"}, {ID: "leo", Name: "Leo"}, {ID: "luna", Name: "Luna"},
			{ID: "orion", Name: "Orion"}, {ID: "iris", Name: "Iris"}, {ID: "aurora", Name: "Aurora"},
			{ID: "celeste", Name: "Celeste"}, {ID: "lumen", Name: "Lumen"},
		},
		OutputFormats: []string{"mp3", "wav", "pcm"},
		Notes:         "Speaks xAI's native /v1/tts payload ({text, voice_id, output_format: {codec}}). Also works directly through authorized CPA Grok accounts in the Proxy tab.",
		DocsURL:       "https://docs.x.ai/",
	}
}

func (xaiAdaptor) SpeechPath(model string) (string, error) { return "/v1/tts", nil }

func (a xaiAdaptor) PrepareSpeech(payload []byte, model string) ([]byte, error) {
	plan, err := a.BuildSpeechRequest(credential{}, payload, model)
	if err != nil {
		return nil, err
	}
	return plan.Body, nil
}

func (xaiAdaptor) BuildSpeechRequest(c credential, payload []byte, model string) (SpeechPlan, error) {
	in, err := parseSpeechInput(payload)
	if err != nil {
		return SpeechPlan{}, err
	}
	voice := firstNonEmpty(in.Voice, c.DefaultVoice, "eve")
	codec := firstNonEmpty(in.Format, "mp3")
	doc := map[string]any{
		"text":     in.Text,
		"voice_id": voice,
		"output_format": map[string]any{
			"codec": codec,
		},
	}
	if in.Language != "" {
		doc["language"] = in.Language
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return SpeechPlan{}, pluginabi.NewError("invalid_request", "cannot encode xAI speech request", 400)
	}
	return SpeechPlan{
		Path:        "/v1/tts",
		Body:        body,
		ContentType: "application/json",
	}, nil
}

func (xaiAdaptor) ClassifyModel(id string) string {
	lower := lowerBase(id)
	if containsAny(lower, []string{"grok-tts", "grok-voice", "tts"}) {
		return modelTypeAudio
	}
	if containsAny(lower, []string{"grok-imagine-image", "grok-2-image"}) {
		return modelTypeImage
	}
	return classifyOpenAIModel(id)
}

func (xaiAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "grok-3-mini", Name: "Grok 3 Mini", Type: modelTypeChat},
		{ID: "grok-imagine-image", Name: "Grok Imagine Image", Type: modelTypeImage},
		{ID: "grok-voice-tts-1.0", Name: "Grok Voice TTS 1.0", Type: modelTypeAudio},
	}
}

func (xaiAdaptor) HTTPEndpoints() []string {
	return append(openAIAdaptor{}.HTTPEndpoints(), "/v1/tts", "/v1/videos/generations")
}

// ---------------------------------------------------------------------------
// Kokoro / Local OpenAI-Compatible Audio (Kokoro-FastAPI, Speaches, Faster-Whisper,
// Orpheus, Chatterbox, F5-TTS, Piper, CosyVoice, Breeze-ASR local servers)
// ---------------------------------------------------------------------------

type kokoroAdaptor struct {
	openAIAdaptor
}

func init() { RegisterAdaptor(kokoroAdaptor{}) }

func (kokoroAdaptor) ID() string          { return "kokoro" }
func (kokoroAdaptor) DisplayName() string { return "Kokoro / Local Audio" }

func (kokoroAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:               "kokoro",
		DisplayName:      "Kokoro / Local Audio Server",
		Category:         "local",
		DefaultBaseURL:   "http://127.0.0.1:8880",
		AuthHeader:       "Authorization: Bearer <key> (optional)",
		AuthHint:         "Optional for local servers (leave blank to use 'local')",
		AllowEmptyAPIKey: true,
		DefaultTTSModel:  "kokoro",
		DefaultSTTModel:  "Systran/faster-whisper-large-v3",
		DefaultVoice:     "af_heart",
		Capabilities:     ProviderCapabilities{Chat: false, Images: false, TTS: true, STT: true, Discovery: true},
		TTSModels: []ModelPreset{
			{ID: "kokoro", Name: "Kokoro-82M (Kokoro-FastAPI)", Kind: "tts", Description: "Fast, natural open-weight 82M TTS"},
			{ID: "tts-1", Name: "OpenAI-Compat Local TTS", Kind: "tts", Description: "Generic alias for Speaches / OpenedAI-Speech / Piper"},
			{ID: "chatterbox", Name: "Resemble Chatterbox", Kind: "tts", Description: "Expressive local Chatterbox TTS server"},
			{ID: "orpheus-3b", Name: "Orpheus 3B", Kind: "tts", Description: "Local Orpheus-3B TTS server"},
			{ID: "f5-tts", Name: "F5-TTS", Kind: "tts", Description: "Local zero-shot F5-TTS server"},
		},
		STTModels: []ModelPreset{
			{ID: "Systran/faster-whisper-large-v3", Name: "Faster-Whisper Large v3", Kind: "stt", Description: "Local Speaches / Faster-Whisper Large v3"},
			{ID: "deepdml/faster-whisper-large-v3-turbo-ct2", Name: "Faster-Whisper Large v3 Turbo", Kind: "stt", Description: "Fast local Whisper v3 Turbo"},
			{ID: "MediaTek-Research/Breeze-ASR-25", Name: "Breeze-ASR-25 (Local)", Kind: "stt", Description: "Local MediaTek Breeze-ASR-25 server"},
		},
		Voices: []VoicePreset{
			{ID: "af_heart", Name: "af_heart (US Female)"},
			{ID: "af_bella", Name: "af_bella (US Female)"},
			{ID: "af_sky", Name: "af_sky (US Female)"},
			{ID: "af_nova", Name: "af_nova (US Female)"},
			{ID: "am_adam", Name: "am_adam (US Male)"},
			{ID: "am_michael", Name: "am_michael (US Male)"},
			{ID: "bf_emma", Name: "bf_emma (UK Female)"},
			{ID: "bm_george", Name: "bm_george (UK Male)"},
		},
		OutputFormats: []string{"mp3", "wav", "opus", "flac", "pcm"},
		Notes:         "Works with Kokoro-FastAPI (:8880), Speaches / Faster-Whisper (:8000), OpenedAI-Speech, Chatterbox, or local Breeze-ASR. API key is optional.",
		DocsURL:       "https://github.com/remsky/Kokoro-FastAPI",
	}
}

func (kokoroAdaptor) ClassifyModel(id string) string { return modelTypeAudio }

func (kokoroAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "kokoro", Name: "Kokoro-82M", Type: modelTypeAudio},
		{ID: "Systran/faster-whisper-large-v3", Name: "Faster-Whisper Large v3", Type: modelTypeAudio},
		{ID: "MediaTek-Research/Breeze-ASR-25", Name: "Breeze-ASR-25", Type: modelTypeAudio},
	}
}

// ---------------------------------------------------------------------------
// Open-Weight Audio Cloud Gateways: SiliconFlow, DeepInfra, Together AI
// ---------------------------------------------------------------------------

type siliconFlowAdaptor struct{ openAIAdaptor }

func init() { RegisterAdaptor(siliconFlowAdaptor{}) }

func (siliconFlowAdaptor) ID() string          { return "siliconflow" }
func (siliconFlowAdaptor) DisplayName() string { return "SiliconFlow" }

func (siliconFlowAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "siliconflow",
		DisplayName:     "SiliconFlow (CosyVoice2, Fish-Speech, IndexTTS, SenseVoice)",
		Category:        "gateway",
		DefaultBaseURL:  "https://api.siliconflow.cn",
		AuthHeader:      "Authorization: Bearer <key>",
		AuthHint:        "SiliconFlow API key (sk-...)",
		DefaultTTSModel: "FunAudioLLM/CosyVoice2-0.5B",
		DefaultSTTModel: "FunAudioLLM/SenseVoiceSmall",
		DefaultVoice:    "FunAudioLLM/CosyVoice2-0.5B:alex",
		Capabilities:    ProviderCapabilities{Chat: true, Images: true, TTS: true, STT: true, Discovery: true},
		TTSModels: []ModelPreset{
			{ID: "FunAudioLLM/CosyVoice2-0.5B", Name: "CosyVoice2 0.5B", Kind: "tts", Description: "Natural multilingual Chinese/English TTS"},
			{ID: "fnlp/MOSS-TTSD-v0.5", Name: "MOSS-TTSD v0.5", Kind: "tts", Description: "Conversational dialogue TTS"},
			{ID: "fishaudio/fish-speech-1.5", Name: "Fish Speech 1.5 (SiliconFlow)", Kind: "tts", Description: "Hosted Fish Speech 1.5"},
			{ID: "IndexTeam/IndexTTS-2", Name: "IndexTTS 2", Kind: "tts", Description: "Expressive zero-shot IndexTTS 2"},
		},
		STTModels: []ModelPreset{
			{ID: "FunAudioLLM/SenseVoiceSmall", Name: "SenseVoice Small", Kind: "stt", Description: "Ultra-fast multilingual ASR with emotion/event tags"},
			{ID: "TeleAI/TeleSpeechASR", Name: "TeleSpeech ASR", Kind: "stt", Description: "Chinese & dialect ASR"},
		},
		Voices: []VoicePreset{
			{ID: "FunAudioLLM/CosyVoice2-0.5B:alex", Name: "Alex (CosyVoice2)"},
			{ID: "FunAudioLLM/CosyVoice2-0.5B:anna", Name: "Anna (CosyVoice2)"},
			{ID: "FunAudioLLM/CosyVoice2-0.5B:bella", Name: "Bella (CosyVoice2)"},
			{ID: "FunAudioLLM/CosyVoice2-0.5B:benjamin", Name: "Benjamin (CosyVoice2)"},
		},
		OutputFormats: []string{"mp3", "wav", "opus", "pcm"},
		Notes:         "OpenAI-compatible cloud gateway for CosyVoice2, MOSS-TTSD, Fish Speech, IndexTTS-2, and SenseVoice.",
		DocsURL:       "https://docs.siliconflow.cn/",
	}
}

func (siliconFlowAdaptor) ClassifyModel(id string) string {
	lower := strings.ToLower(id)
	if containsAny(lower, []string{"cosyvoice", "fish-speech", "indextts", "moss-ttsd", "sensevoice", "telespeech", "tts", "whisper"}) {
		return modelTypeAudio
	}
	return classifyOpenAIModel(id)
}

func (siliconFlowAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "FunAudioLLM/CosyVoice2-0.5B", Name: "CosyVoice2 0.5B", Type: modelTypeAudio},
		{ID: "fishaudio/fish-speech-1.5", Name: "Fish Speech 1.5", Type: modelTypeAudio},
		{ID: "FunAudioLLM/SenseVoiceSmall", Name: "SenseVoice Small", Type: modelTypeAudio},
	}
}

type deepInfraAdaptor struct{ openAIAdaptor }

func init() { RegisterAdaptor(deepInfraAdaptor{}) }

func (deepInfraAdaptor) ID() string          { return "deepinfra" }
func (deepInfraAdaptor) DisplayName() string { return "DeepInfra" }

func (deepInfraAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "deepinfra",
		DisplayName:     "DeepInfra (Kokoro, Zonos, CSM, Chatterbox, Parakeet, Whisper)",
		Category:        "gateway",
		DefaultBaseURL:  "https://api.deepinfra.com/v1/openai",
		AuthHeader:      "Authorization: Bearer <key>",
		AuthHint:        "DeepInfra API token",
		DefaultTTSModel: "hexgrad/Kokoro-82M",
		DefaultSTTModel: "openai/whisper-large-v3-turbo",
		DefaultVoice:    "af_heart",
		Capabilities:    ProviderCapabilities{Chat: true, Images: true, TTS: true, STT: true, Discovery: true},
		TTSModels: []ModelPreset{
			{ID: "hexgrad/Kokoro-82M", Name: "Kokoro-82M", Kind: "tts", Description: "Fast, natural open-weight TTS"},
			{ID: "Zyphra/Zonos-v0.1-hybrid", Name: "Zyphra Zonos Hybrid", Kind: "tts", Description: "Expressive multilingual Zonos TTS"},
			{ID: "sesame/csm-1b", Name: "Sesame CSM 1B", Kind: "tts", Description: "Conversational Speech Model 1B"},
			{ID: "canopylabs/orpheus-3b-0.1-ft", Name: "Orpheus 3B", Kind: "tts", Description: "Expressive Orpheus 3B TTS"},
			{ID: "ResembleAI/chatterbox", Name: "Resemble Chatterbox", Kind: "tts", Description: "Expressive zero-shot Chatterbox TTS"},
		},
		STTModels: []ModelPreset{
			{ID: "openai/whisper-large-v3-turbo", Name: "Whisper Large v3 Turbo", Kind: "stt", Description: "Fast Whisper v3 Turbo on DeepInfra"},
			{ID: "openai/whisper-large-v3", Name: "Whisper Large v3", Kind: "stt", Description: "Full Whisper Large v3"},
			{ID: "nvidia/parakeet-tdt-0.6b-v2", Name: "NVIDIA Parakeet TDT 0.6B v2", Kind: "stt", Description: "Ultra-fast high-accuracy English ASR"},
		},
		Voices: []VoicePreset{
			{ID: "af_heart", Name: "af_heart (Kokoro)"},
			{ID: "af_bella", Name: "af_bella (Kokoro)"},
			{ID: "am_adam", Name: "am_adam (Kokoro)"},
			{ID: "tara", Name: "Tara (Orpheus)"},
		},
		OutputFormats: []string{"mp3", "wav", "opus", "flac", "pcm"},
		Notes:         "OpenAI-compatible endpoint at https://api.deepinfra.com/v1/openai (paths /audio/speech, /audio/transcriptions).",
		DocsURL:       "https://deepinfra.com/docs/openai_api",
	}
}

func (deepInfraAdaptor) ModelsPath() string                       { return "/models" }
func (deepInfraAdaptor) ChatPath(model string) (string, error)    { return "/chat/completions", nil }
func (deepInfraAdaptor) SpeechPath(model string) (string, error)  { return "/audio/speech", nil }
func (deepInfraAdaptor) TranscriptionsPath(string) (string, error) { return "/audio/transcriptions", nil }
func (deepInfraAdaptor) ImagePath(model string, edits bool) (string, error) {
	if edits {
		return "/images/edits", nil
	}
	return "/images/generations", nil
}
func (deepInfraAdaptor) ClassifyModel(id string) string {
	lower := strings.ToLower(id)
	if containsAny(lower, []string{"kokoro", "zonos", "csm-", "orpheus", "chatterbox", "whisper", "parakeet", "tts"}) {
		return modelTypeAudio
	}
	return classifyOpenAIModel(id)
}
func (deepInfraAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "hexgrad/Kokoro-82M", Name: "Kokoro-82M", Type: modelTypeAudio},
		{ID: "Zyphra/Zonos-v0.1-hybrid", Name: "Zyphra Zonos Hybrid", Type: modelTypeAudio},
		{ID: "sesame/csm-1b", Name: "Sesame CSM 1B", Type: modelTypeAudio},
		{ID: "openai/whisper-large-v3-turbo", Name: "Whisper Large v3 Turbo", Type: modelTypeAudio},
		{ID: "nvidia/parakeet-tdt-0.6b-v2", Name: "NVIDIA Parakeet TDT 0.6B v2", Type: modelTypeAudio},
	}
}
func (deepInfraAdaptor) HTTPEndpoints() []string {
	return []string{"/chat/completions", "/models", "/audio/speech", "/audio/transcriptions", "/images/generations", "/embeddings"}
}

type togetherAdaptor struct{ openAIAdaptor }

func init() { RegisterAdaptor(togetherAdaptor{}) }

func (togetherAdaptor) ID() string          { return "together" }
func (togetherAdaptor) DisplayName() string { return "Together AI" }

func (togetherAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "together",
		DisplayName:     "Together AI (Cartesia Sonic, Kokoro, Orpheus, Whisper)",
		Category:        "gateway",
		DefaultBaseURL:  "https://api.together.xyz",
		AuthHeader:      "Authorization: Bearer <key>",
		AuthHint:        "Together AI API key",
		DefaultTTSModel: "cartesia/sonic-2",
		DefaultSTTModel: "openai/whisper-large-v3",
		DefaultVoice:    "laidback woman",
		Capabilities:    ProviderCapabilities{Chat: true, Images: true, TTS: true, STT: true, Discovery: true},
		TTSModels: []ModelPreset{
			{ID: "cartesia/sonic-2", Name: "Cartesia Sonic 2 (Together)", Kind: "tts", Description: "Hosted Cartesia Sonic 2 via Together"},
			{ID: "canopylabs/orpheus-3b-0.1-ft", Name: "Orpheus 3B (Together)", Kind: "tts", Description: "Expressive Orpheus 3B TTS"},
			{ID: "hexgrad/Kokoro-82M", Name: "Kokoro-82M (Together)", Kind: "tts", Description: "Hosted Kokoro-82M TTS"},
		},
		STTModels: []ModelPreset{
			{ID: "openai/whisper-large-v3", Name: "Whisper Large v3 (Together)", Kind: "stt", Description: "Fast managed Whisper Large v3"},
		},
		Voices: []VoicePreset{
			{ID: "laidback woman", Name: "Laidback Woman (Sonic)"},
			{ID: "tara", Name: "Tara (Orpheus)"},
			{ID: "af_heart", Name: "af_heart (Kokoro)"},
		},
		OutputFormats: []string{"mp3", "wav", "raw"},
		Notes:         "OpenAI-compatible audio endpoints under https://api.together.xyz/v1/audio/{speech,transcriptions}.",
		DocsURL:       "https://docs.together.ai/docs/text-to-speech",
	}
}

func (togetherAdaptor) ClassifyModel(id string) string {
	lower := strings.ToLower(id)
	if containsAny(lower, []string{"sonic", "orpheus", "kokoro", "whisper", "tts"}) {
		return modelTypeAudio
	}
	return classifyOpenAIModel(id)
}

func (togetherAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "cartesia/sonic-2", Name: "Cartesia Sonic 2", Type: modelTypeAudio},
		{ID: "canopylabs/orpheus-3b-0.1-ft", Name: "Orpheus 3B", Type: modelTypeAudio},
		{ID: "openai/whisper-large-v3", Name: "Whisper Large v3", Type: modelTypeAudio},
	}
}
