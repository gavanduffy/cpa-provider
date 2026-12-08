package main

import (
	"fmt"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

const (
	providerID = "openextra"
	pluginID   = "openextra"
	pluginName = "OpenExtra"
)

type config struct {
	// APIBase is the default OpenAI-compatible API origin. Each credential may
	// override it with its own base_url.
	APIBase string `yaml:"api_base"`
	// APIType selects the default API family ("openai", "azure", ...).
	// Credentials may override it with api_type.
	APIType string `yaml:"api_type"`
	// Organization is an optional OpenAI-Organization header sent upstream.
	Organization string `yaml:"organization"`
	// Project is an optional OpenAI-Project header sent upstream.
	Project string `yaml:"project"`
	// SpeechModel is the upstream TTS model. CPA's speech endpoint normalizes
	// the client model to xAI names, so the real upstream model must come
	// from configuration.
	SpeechModel string `yaml:"speech_model"`
	// STTModel is the default upstream transcription model used by the
	// management transcription route when the caller names none.
	STTModel string `yaml:"stt_model"`
	// ImageModel is the default upstream image model used by the management
	// images route when the caller names none.
	ImageModel string `yaml:"image_model"`
	// ClaimSpeechModels registers the generic speech model names (tts-1,
	// tts-1-hd, gpt-4o-mini-tts, grok-tts) under this provider so CPA's
	// /v1/audio/speech endpoint can route to OpenAI-compatible upstreams.
	// It defaults to false so installing this plugin never diverts speech
	// traffic away from providers such as xAI that already serve those names.
	ClaimSpeechModels bool `yaml:"claim_speech_models"`
	// Endpoints overrides individual upstream paths by logical name (chat,
	// models, images, images_edits, speech, transcriptions, embeddings).
	// Credentials may override these per account.
	Endpoints map[string]string `yaml:"endpoints"`
	// MaxConcurrency bounds simultaneous requests per credential.
	MaxConcurrency int `yaml:"max_concurrency"`
}

var configMu sync.RWMutex
var currentConfig = defaults()

func defaults() config {
	return config{
		APIBase:           "https://api.openai.com",
		APIType:           "openai",
		SpeechModel:       "tts-1",
		STTModel:          "whisper-1",
		ImageModel:        "gpt-image-1",
		ClaimSpeechModels: false,
		MaxConcurrency:    3,
	}
}

func getConfig() config { configMu.RLock(); defer configMu.RUnlock(); return currentConfig }

func configure(raw []byte) error {
	c := defaults()
	if len(raw) > 0 {
		if err := yaml.Unmarshal(raw, &c); err != nil {
			return fmt.Errorf("invalid plugin configuration")
		}
	}
	c.APIBase = strings.TrimRight(strings.TrimSpace(c.APIBase), "/")
	if !strings.HasPrefix(c.APIBase, "https://") && !strings.HasPrefix(c.APIBase, "http://") {
		return fmt.Errorf("invalid OpenExtra plugin configuration: api_base must be an http(s) URL")
	}
	c.APIType = strings.ToLower(strings.TrimSpace(c.APIType))
	if _, err := adaptorFor(c.APIType); err != nil {
		return fmt.Errorf("invalid OpenExtra plugin configuration: %s", err.Error())
	}
	c.Organization = strings.TrimSpace(c.Organization)
	c.Project = strings.TrimSpace(c.Project)
	c.SpeechModel = strings.TrimSpace(c.SpeechModel)
	if c.SpeechModel == "" || len(c.SpeechModel) > 128 || strings.ContainsAny(c.SpeechModel, "\r\n\t ") {
		return fmt.Errorf("invalid OpenExtra plugin configuration: speech_model must be a short model name")
	}
	c.STTModel = strings.TrimSpace(c.STTModel)
	if c.STTModel == "" || len(c.STTModel) > 128 || strings.ContainsAny(c.STTModel, "\r\n\t ") {
		return fmt.Errorf("invalid OpenExtra plugin configuration: stt_model must be a short model name")
	}
	c.ImageModel = strings.TrimSpace(c.ImageModel)
	if c.ImageModel == "" || len(c.ImageModel) > 128 || strings.ContainsAny(c.ImageModel, "\r\n\t ") {
		return fmt.Errorf("invalid OpenExtra plugin configuration: image_model must be a short model name")
	}
	if c.MaxConcurrency < 1 || c.MaxConcurrency > 100 {
		return fmt.Errorf("invalid OpenExtra plugin configuration: max_concurrency must be 1-100")
	}
	configMu.Lock()
	currentConfig = c
	configMu.Unlock()
	return nil
}
