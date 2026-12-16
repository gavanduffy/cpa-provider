package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
)

// Adaptor translates CPA's format-tagged executions onto one upstream API
// family. CPA hands the plugin chat ("openai"), image ("openai-image") and
// speech ("openai-speech") payloads; the adaptor decides the upstream path,
// headers and body shape for each. Adding a provider means implementing this
// interface and registering it in init: no executor, model, management or
// registration code changes.
type Adaptor interface {
	// ID is the api_type key used in plugin config and credentials.
	ID() string
	// DisplayName is the human-readable API family name.
	DisplayName() string
	// Headers builds the upstream auth headers for a credential.
	Headers(c credential) map[string]string
	// ModelsPath is the upstream model-discovery path ("" disables discovery).
	ModelsPath() string
	// ChatPath is the upstream chat-completions path for a model.
	ChatPath(model string) (string, error)
	// PrepareChat adapts a CPA chat payload for the upstream.
	PrepareChat(payload []byte, model string) ([]byte, error)
	// ImagePath is the upstream images path for a model; edits selects the
	// edits endpoint.
	ImagePath(model string, edits bool) (string, error)
	// PrepareImage adapts a CPA image payload for the upstream. contentType
	// is the inbound content type; the returned content type must be sent
	// upstream with the returned body.
	PrepareImage(payload []byte, model, contentType string, stream bool) (body []byte, outContentType string, err error)
	// SpeechPath is the upstream text-to-speech path for a model.
	SpeechPath(model string) (string, error)
	// PrepareSpeech adapts a CPA speech payload for the upstream.
	PrepareSpeech(payload []byte, model string) ([]byte, error)
	// TranscriptionsPath is the upstream transcription path for a model.
	TranscriptionsPath(model string) (string, error)
	// ClassifyModel maps an upstream model id onto a registry type
	// (modelTypeChat, modelTypeAudio or modelTypeImage).
	ClassifyModel(id string) string
	// FallbackSeeds is the static catalogue used when discovery is
	// unavailable. Speech names that CPA gates (claim_speech_models) do not
	// belong here; see ClaimableSpeechSeeds.
	FallbackSeeds() []modelSeed
	// ClaimableSpeechSeeds lists the generic speech names registered only
	// when claim_speech_models is true.
	ClaimableSpeechSeeds() []modelSeed
	// HTTPEndpoints lists upstream path suffixes executor.http_request may
	// call. Paths are matched case-insensitively by suffix.
	HTTPEndpoints() []string
	// MapError converts an upstream refusal into a CPA-routable error.
	MapError(status int, body []byte) error
}

// SpeechPlan describes a fully prepared upstream TTS request.
type SpeechPlan struct {
	Path        string
	Headers     map[string]string
	Body        []byte
	ContentType string
}

// SpeechRequestBuilder is an optional interface for adaptors whose TTS API
// needs custom headers (e.g. Fish Audio's "model" header), voice-in-path URLs
// (e.g. Breeze / ElevenLabs), or query parameters (e.g. Deepgram).
type SpeechRequestBuilder interface {
	BuildSpeechRequest(c credential, payload []byte, model string) (SpeechPlan, error)
}

// TranscriptionPlan describes a fully prepared upstream STT request.
type TranscriptionPlan struct {
	Path        string
	Headers     map[string]string
	Body        []byte
	ContentType string
}

// TranscriptionRequestBuilder is an optional interface for adaptors whose STT
// API uses non-OpenAI multipart field names (e.g. Fish ASR's "audio",
// ElevenLabs' "model_id") or raw audio uploads (e.g. Deepgram /v1/listen).
type TranscriptionRequestBuilder interface {
	BuildTranscriptionRequest(c credential, rawBody []byte, contentType, model string) (TranscriptionPlan, error)
}

// TranscriptionResponseNormalizer is an optional interface for adaptors whose
// STT JSON response does not place the transcript at top-level "text".
type TranscriptionResponseNormalizer interface {
	NormalizeTranscriptionResponse(body []byte) []byte
}

// SpeechResponseNormalizer is an optional interface for adaptors whose TTS
// endpoint wraps audio inside a JSON envelope (e.g. Gemini generateContent
// inlineData PCM) rather than returning raw audio bytes directly.
type SpeechResponseNormalizer interface {
	NormalizeSpeechResponse(body []byte, contentType string) (audio []byte, outContentType string, err error)
}

// TranscriptionExecutor is an optional interface for adaptors whose STT flow
// requires multiple upstream HTTP calls (e.g. AssemblyAI upload -> transcript
// creation -> status polling).
type TranscriptionExecutor interface {
	ExecuteTranscription(c credential, rawBody []byte, contentType, model string, sender httpSender) ([]byte, error)
}

// ModelPreset describes one known model for a provider in the management UI.
type ModelPreset struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Description string `json:"description,omitempty"`
}

// VoicePreset describes one known voice/reference_id for a provider.
type VoicePreset struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// ProviderCapabilities advertises which APIs an adaptor supports.
type ProviderCapabilities struct {
	Chat      bool `json:"chat"`
	Images    bool `json:"images"`
	TTS       bool `json:"tts"`
	STT       bool `json:"stt"`
	Discovery bool `json:"discovery"`
}

// ProviderMeta exposes rich provider metadata to the OpenExtra management API
// and embedded Web UI so users can configure any provider with minimal effort.
type ProviderMeta struct {
	ID               string               `json:"id"`
	DisplayName      string               `json:"display_name"`
	Category         string               `json:"category"`
	DefaultBaseURL   string               `json:"default_base_url"`
	AuthHeader       string               `json:"auth_header"`
	AuthHint         string               `json:"auth_hint"`
	AllowEmptyAPIKey bool                 `json:"allow_empty_api_key,omitempty"`
	DefaultTTSModel  string               `json:"default_tts_model,omitempty"`
	DefaultSTTModel  string               `json:"default_stt_model,omitempty"`
	DefaultVoice     string               `json:"default_voice,omitempty"`
	Capabilities     ProviderCapabilities `json:"capabilities"`
	TTSModels        []ModelPreset        `json:"tts_models,omitempty"`
	STTModels        []ModelPreset        `json:"stt_models,omitempty"`
	Voices           []VoicePreset        `json:"voices,omitempty"`
	OutputFormats    []string             `json:"output_formats,omitempty"`
	Notes            string               `json:"notes,omitempty"`
	DocsURL          string               `json:"docs_url,omitempty"`
}

// AdaptorDescriptor is an optional interface adaptors implement to publish
// rich UI metadata, default URLs, and curated TTS/STT model & voice presets.
type AdaptorDescriptor interface {
	Meta() ProviderMeta
}

var adaptorRegistry = map[string]Adaptor{}

// RegisterAdaptor publishes an API family. Call it from init in the
// adaptor's file; duplicate IDs replace earlier registrations.
func RegisterAdaptor(a Adaptor) {
	if a == nil || strings.TrimSpace(a.ID()) == "" {
		return
	}
	adaptorRegistry[strings.ToLower(strings.TrimSpace(a.ID()))] = a
}

// adaptorFor resolves an api_type key, used by credentials and config.
// The error names every supported adaptor so misconfiguration is actionable.
func adaptorFor(id string) (Adaptor, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if a, ok := adaptorRegistry[id]; ok {
		return a, nil
	}
	return nil, pluginabi.NewError("invalid_auth", fmt.Sprintf("unsupported api_type %q (supported: %s)", id, strings.Join(supportedAdaptors(), ", ")), 401)
}

func supportedAdaptors() []string {
	ids := make([]string, 0, len(adaptorRegistry))
	for id := range adaptorRegistry {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// adaptorForCredential picks the API family for one account: the
// credential's api_type wins, otherwise the plugin default applies.
func adaptorForCredential(c credential) (Adaptor, error) {
	if strings.TrimSpace(c.APIType) != "" {
		return adaptorFor(c.APIType)
	}
	return adaptorFor(getConfig().APIType)
}

// claimableSpeechIDs reports whether id is a generic speech name gated by
// claim_speech_models for the given adaptor.
func claimableSpeechIDs(a Adaptor, id string) bool {
	lower := strings.ToLower(strings.TrimSpace(id))
	for _, seed := range a.ClaimableSpeechSeeds() {
		if strings.ToLower(strings.TrimSpace(seed.ID)) == lower {
			return true
		}
	}
	return false
}

// describeAdaptor returns rich metadata for an adaptor, falling back to
// sensible defaults when an adaptor does not implement AdaptorDescriptor.
func describeAdaptor(a Adaptor) ProviderMeta {
	if d, ok := a.(AdaptorDescriptor); ok {
		return d.Meta()
	}
	return ProviderMeta{
		ID:             a.ID(),
		DisplayName:    a.DisplayName(),
		Category:       "multimodal",
		DefaultBaseURL: "https://api.openai.com",
		AuthHeader:     "Authorization: Bearer <key>",
		AuthHint:       "Provider API key",
		Capabilities: ProviderCapabilities{
			Chat:      true,
			Images:    true,
			TTS:       true,
			STT:       true,
			Discovery: strings.TrimSpace(a.ModelsPath()) != "",
		},
		OutputFormats: []string{"mp3", "opus", "aac", "flac", "wav", "pcm"},
	}
}

func allProviderMetas() []ProviderMeta {
	ids := supportedAdaptors()
	out := make([]ProviderMeta, 0, len(ids))
	for _, id := range ids {
		if a, ok := adaptorRegistry[id]; ok {
			out = append(out, describeAdaptor(a))
		}
	}
	return out
}

func defaultBaseURLFor(apiType string) string {
	a, err := adaptorFor(apiType)
	if err != nil {
		return getConfig().APIBase
	}
	if base := strings.TrimRight(strings.TrimSpace(describeAdaptor(a).DefaultBaseURL), "/"); base != "" {
		return base
	}
	return getConfig().APIBase
}

func adaptorAllowsEmptyKey(apiType string) bool {
	a, err := adaptorFor(apiType)
	if err != nil {
		return false
	}
	return describeAdaptor(a).AllowEmptyAPIKey
}

// speechInput is the normalized parsed form of either an OpenAI
// /v1/audio/speech payload or CPA's xAI-normalized speech payload.
type speechInput struct {
	Text         string
	Voice        string
	Model        string
	Format       string
	Language     string
	Speed        *float64
	Instructions string
}

func parseSpeechInput(payload []byte) (speechInput, error) {
	var in struct {
		Text           string          `json:"text"`
		Input          string          `json:"input"`
		VoiceID        string          `json:"voice_id"`
		Voice          string          `json:"voice"`
		ReferenceID    string          `json:"reference_id"`
		Model          string          `json:"model"`
		Language       string          `json:"language"`
		Speed          *float64        `json:"speed"`
		Instructions   string          `json:"instructions"`
		ResponseFormat string          `json:"response_format"`
		Format         string          `json:"format"`
		OutputFormat   json.RawMessage `json:"output_format"`
	}
	if len(bytes.TrimSpace(payload)) == 0 {
		return speechInput{}, pluginabi.NewError("invalid_request", "speech request body is required", 400)
	}
	if err := json.Unmarshal(payload, &in); err != nil {
		return speechInput{}, pluginabi.NewError("invalid_request", "invalid speech request", 400)
	}
	text := firstNonEmpty(in.Text, in.Input)
	if strings.TrimSpace(text) == "" {
		return speechInput{}, pluginabi.NewError("invalid_request", "speech input is required", 400)
	}
	return speechInput{
		Text:         text,
		Voice:        firstNonEmpty(in.ReferenceID, in.VoiceID, in.Voice),
		Model:        stripModelPrefix(in.Model),
		Format:       strings.ToLower(firstNonEmpty(in.ResponseFormat, in.Format, speechResponseFormat(in.OutputFormat))),
		Language:     strings.TrimSpace(in.Language),
		Speed:        in.Speed,
		Instructions: strings.TrimSpace(in.Instructions),
	}, nil
}

// buildSpeechPlan delegates to a SpeechRequestBuilder if the adaptor implements
// one, or falls back to the classic SpeechPath + PrepareSpeech pair.
func buildSpeechPlan(a Adaptor, c credential, payload []byte, model string) (SpeechPlan, error) {
	if builder, ok := a.(SpeechRequestBuilder); ok {
		plan, err := builder.BuildSpeechRequest(c, payload, model)
		if err != nil {
			return SpeechPlan{}, err
		}
		path, err := resolveEndpoint(c, EndpointSpeech, plan.Path)
		if err != nil {
			return SpeechPlan{}, err
		}
		plan.Path = path
		if plan.ContentType == "" {
			plan.ContentType = "application/json"
		}
		return plan, nil
	}
	defaultPath, err := a.SpeechPath(model)
	if err != nil {
		return SpeechPlan{}, err
	}
	path, err := resolveEndpoint(c, EndpointSpeech, defaultPath)
	if err != nil {
		return SpeechPlan{}, err
	}
	body, err := a.PrepareSpeech(payload, model)
	if err != nil {
		return SpeechPlan{}, err
	}
	return SpeechPlan{
		Path:        path,
		Body:        body,
		ContentType: "application/json",
	}, nil
}

// buildTranscriptionPlan delegates to a TranscriptionRequestBuilder if the
// adaptor implements one, or falls back to OpenAI-compatible multipart restamping.
func buildTranscriptionPlan(a Adaptor, c credential, rawBody []byte, contentType, model string) (TranscriptionPlan, error) {
	if builder, ok := a.(TranscriptionRequestBuilder); ok {
		plan, err := builder.BuildTranscriptionRequest(c, rawBody, contentType, model)
		if err != nil {
			return TranscriptionPlan{}, err
		}
		path, err := resolveEndpoint(c, EndpointTranscriptions, plan.Path)
		if err != nil {
			return TranscriptionPlan{}, err
		}
		plan.Path = path
		return plan, nil
	}
	defaultPath, err := a.TranscriptionsPath(model)
	if err != nil {
		return TranscriptionPlan{}, err
	}
	path, err := resolveEndpoint(c, EndpointTranscriptions, defaultPath)
	if err != nil {
		return TranscriptionPlan{}, err
	}
	body, outType, err := restampMultipartModel(rawBody, model, contentType, nil)
	if err != nil {
		return TranscriptionPlan{}, err
	}
	return TranscriptionPlan{
		Path:        path,
		Body:        body,
		ContentType: outType,
	}, nil
}

func normalizeTranscription(a Adaptor, body []byte) []byte {
	if normalizer, ok := a.(TranscriptionResponseNormalizer); ok {
		return normalizer.NormalizeTranscriptionResponse(body)
	}
	return bytes.Clone(body)
}

func normalizeSpeech(a Adaptor, body []byte, contentType string) ([]byte, string, error) {
	if normalizer, ok := a.(SpeechResponseNormalizer); ok {
		return normalizer.NormalizeSpeechResponse(body, contentType)
	}
	return bytes.Clone(body), contentType, nil
}
