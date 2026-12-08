package main

import (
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
