package main

import (
	"fmt"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
)

// Logical endpoint keys for path overrides. A credential's endpoints map
// wins over the plugin config's; both fall back to the adaptor default.
const (
	EndpointChat           = "chat"
	EndpointCompletions    = "completions"
	EndpointModels         = "models"
	EndpointImages         = "images"
	EndpointImagesEdits    = "images_edits"
	EndpointSpeech         = "speech"
	EndpointTranscriptions = "transcriptions"
	EndpointEmbeddings     = "embeddings"
	EndpointFIM            = "fim"
	EndpointOCR            = "ocr"
)

// resolveEndpoint applies a configured path override for key, falling back
// to def (usually the adaptor's path). Overrides let basic OpenAI-compatible
// servers that mount the API under a prefix (or rename a route) work without
// a new adaptor.
func resolveEndpoint(c credential, key, def string) (string, error) {
	override := ""
	for k, v := range c.Endpoints {
		if strings.EqualFold(strings.TrimSpace(k), key) {
			override = strings.TrimSpace(v)
			break
		}
	}
	if override == "" {
		for k, v := range getConfig().Endpoints {
			if strings.EqualFold(strings.TrimSpace(k), key) {
				override = strings.TrimSpace(v)
				break
			}
		}
	}
	if override == "" {
		return def, nil
	}
	if err := validateEndpointPath(key, override); err != nil {
		return "", err
	}
	return override, nil
}

func validateEndpointPath(key, path string) error {
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "://") ||
		strings.ContainsAny(path, " \r\n\t") || len(path) > 256 {
		return pluginabi.NewError("invalid_request", fmt.Sprintf("invalid %s endpoint path override", key), 400)
	}
	return nil
}

// overridePaths returns every configured override value for allowlisting.
func overridePaths(c credential) []string {
	seen := map[string]bool{}
	var out []string
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			return
		}
		seen[v] = true
		out = append(out, v)
	}
	for _, v := range getConfig().Endpoints {
		add(v)
	}
	for _, v := range c.Endpoints {
		add(v)
	}
	return out
}
