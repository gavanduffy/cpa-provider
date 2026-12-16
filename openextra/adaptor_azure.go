package main

import (
	"net/url"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
)

// azureAPIVersion is sent on every Azure OpenAI data-plane call.
const azureAPIVersion = "2024-10-21"

// azureAdaptor serves Azure OpenAI deployments. It speaks the same JSON
// shapes as OpenAI but routes by deployment name, authenticates with an
// api-key header, and versions every path with api-version.
type azureAdaptor struct{}

func init() { RegisterAdaptor(azureAdaptor{}) }

func (azureAdaptor) ID() string          { return "azure" }
func (azureAdaptor) DisplayName() string { return "Azure OpenAI" }

func (azureAdaptor) Meta() ProviderMeta {
	return ProviderMeta{
		ID:              "azure",
		DisplayName:     "Azure OpenAI",
		Category:        "multimodal",
		DefaultBaseURL:  "https://your-resource.openai.azure.com",
		AuthHeader:      "api-key: <key>",
		AuthHint:        "Azure OpenAI resource key",
		DefaultTTSModel: "tts",
		DefaultSTTModel: "whisper",
		DefaultVoice:    "alloy",
		Capabilities:    ProviderCapabilities{Chat: true, Images: true, TTS: true, STT: true, Discovery: true},
		TTSModels: []ModelPreset{
			{ID: "tts", Name: "Azure TTS Deployment", Kind: "tts", Description: "Your Azure TTS deployment name"},
			{ID: "tts-hd", Name: "Azure TTS HD Deployment", Kind: "tts", Description: "Your Azure TTS-HD deployment name"},
		},
		STTModels: []ModelPreset{
			{ID: "whisper", Name: "Azure Whisper Deployment", Kind: "stt", Description: "Your Azure Whisper deployment name"},
		},
		Voices: []VoicePreset{
			{ID: "alloy", Name: "Alloy"}, {ID: "echo", Name: "Echo"}, {ID: "fable", Name: "Fable"},
			{ID: "onyx", Name: "Onyx"}, {ID: "nova", Name: "Nova"}, {ID: "shimmer", Name: "Shimmer"},
		},
		OutputFormats: []string{"mp3", "opus", "aac", "flac", "wav", "pcm"},
		Notes:         "Routes by deployment name using api-key header and api-version=" + azureAPIVersion + ".",
		DocsURL:       "https://learn.microsoft.com/azure/ai-services/openai/",
	}
}

func (azureAdaptor) Headers(c credential) map[string]string {
	return map[string]string{
		"api-key":    c.APIKey,
		"User-Agent": "openextra-cpa-plugin/" + pluginVersion,
	}
}

func (azureAdaptor) ModelsPath() string { return "/openai/models?api-version=" + azureAPIVersion }

// deploymentName validates that a model resolves to one Azure path segment.
func deploymentName(model string) (string, error) {
	name := stripModelPrefix(model)
	if name == "" || len(name) > 128 || strings.ContainsAny(name, "/?#\r\n\t ") {
		return "", pluginabi.NewError("invalid_request", "invalid Azure deployment name", 400)
	}
	return name, nil
}

func azurePath(deployment, operation string) string {
	return "/openai/deployments/" + url.PathEscape(deployment) + operation + "?api-version=" + azureAPIVersion
}

func (azureAdaptor) ChatPath(model string) (string, error) {
	deployment, err := deploymentName(model)
	if err != nil {
		return "", err
	}
	return azurePath(deployment, "/chat/completions"), nil
}

func (azureAdaptor) PrepareChat(payload []byte, model string) ([]byte, error) {
	deployment, err := deploymentName(model)
	if err != nil {
		return nil, err
	}
	prepared, err := openAIAdaptor{}.PrepareChat(payload, model)
	if err != nil {
		return nil, err
	}
	return setModelField(prepared, deployment)
}

func (azureAdaptor) ImagePath(model string, edits bool) (string, error) {
	deployment, err := deploymentName(model)
	if err != nil {
		return "", err
	}
	if edits {
		return azurePath(deployment, "/images/edits"), nil
	}
	return azurePath(deployment, "/images/generations"), nil
}

func (azureAdaptor) PrepareImage(payload []byte, model, contentType string, stream bool) ([]byte, string, error) {
	deployment, err := deploymentName(model)
	if err != nil {
		return nil, "", err
	}
	return openAIAdaptor{}.PrepareImage(payload, deployment, contentType, stream)
}

func (azureAdaptor) SpeechPath(model string) (string, error) {
	deployment, err := deploymentName(model)
	if err != nil {
		return "", err
	}
	return azurePath(deployment, "/audio/speech"), nil
}

func (azureAdaptor) PrepareSpeech(payload []byte, model string) ([]byte, error) {
	deployment, err := deploymentName(model)
	if err != nil {
		return nil, err
	}
	return speechUpstreamBody(payload, deployment)
}

func (azureAdaptor) TranscriptionsPath(model string) (string, error) {
	deployment, err := deploymentName(model)
	if err != nil {
		return "", err
	}
	return azurePath(deployment, "/audio/transcriptions"), nil
}

func (azureAdaptor) ClassifyModel(id string) string {
	// Deployment names are customer-chosen, so family sniffing only works
	// when the deployment mirrors the upstream model name.
	return classifyOpenAIModel(id)
}

func (azureAdaptor) FallbackSeeds() []modelSeed {
	return []modelSeed{
		{ID: "gpt-4o-mini", Name: "GPT-4o mini deployment", Type: modelTypeChat},
		{ID: "gpt-image-1", Name: "GPT Image 1 deployment", Type: modelTypeImage},
		{ID: "whisper-1", Name: "Whisper 1 deployment", Type: modelTypeAudio},
	}
}

func (azureAdaptor) ClaimableSpeechSeeds() []modelSeed {
	return openAIAdaptor{}.ClaimableSpeechSeeds()
}

func (azureAdaptor) HTTPEndpoints() []string {
	return []string{
		"/chat/completions",
		"/completions",
		"/models",
		"/audio/speech",
		"/audio/transcriptions",
		"/audio/translations",
		"/images/generations",
		"/images/edits",
		"/embeddings",
	}
}

func (azureAdaptor) MapError(status int, body []byte) error {
	// Azure error documents are OpenAI-shaped.
	return upstreamError(status, body)
}
