package main

import (
	"embed"
	"net/http"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

const resourcePrefix = "/v0/resource/plugins/" + pluginID

func resourceAssetURL(name string) string { return resourcePrefix + "/" + name }

//go:embed assets/logo.svg
var logoSVG []byte

//go:embed assets/icon.svg
var iconSVG []byte

//go:embed ui/studio.html ui/studio.css ui/app.mjs ui/realtime.mjs
var uiAssets embed.FS

var uiAssetSpecs = map[string]struct {
	file        string
	contentType string
}{
	"studio":       {file: "ui/studio.html", contentType: "text/html; charset=utf-8"},
	"studio.css":   {file: "ui/studio.css", contentType: "text/css; charset=utf-8"},
	"app.mjs":      {file: "ui/app.mjs", contentType: "text/javascript; charset=utf-8"},
	"realtime.mjs": {file: "ui/realtime.mjs", contentType: "text/javascript; charset=utf-8"},
}

func handleManagementResource(req pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
	if !strings.HasPrefix(req.Path, resourcePrefix+"/") {
		return pluginapi.ManagementResponse{StatusCode: http.StatusNotFound, Body: []byte("not found")}, nil
	}
	if req.Method != http.MethodGet {
		return pluginapi.ManagementResponse{
			StatusCode: http.StatusMethodNotAllowed,
			Headers:    http.Header{"Allow": {http.MethodGet}},
			Body:       []byte("method not allowed"),
		}, nil
	}
	name := strings.TrimPrefix(req.Path, resourcePrefix+"/")
	switch name {
	case "logo.svg", "icon.svg":
		body := logoSVG
		if name == "icon.svg" {
			body = iconSVG
		}
		return pluginapi.ManagementResponse{
			StatusCode: http.StatusOK,
			Headers: http.Header{
				"Content-Type":            {"image/svg+xml"},
				"Cache-Control":           {"public, max-age=86400"},
				"X-Content-Type-Options":  {"nosniff"},
				"Content-Security-Policy": {"default-src 'none'; style-src 'unsafe-inline'"},
			},
			Body: append([]byte(nil), body...),
		}, nil
	}
	spec, ok := uiAssetSpecs[name]
	if !ok {
		return pluginapi.ManagementResponse{StatusCode: http.StatusNotFound, Body: []byte("not found")}, nil
	}
	content, err := uiAssets.ReadFile(spec.file)
	if err != nil {
		return pluginapi.ManagementResponse{StatusCode: http.StatusInternalServerError, Body: []byte("asset unavailable")}, nil
	}
	return pluginapi.ManagementResponse{
		StatusCode: http.StatusOK,
		Headers: http.Header{
			"Content-Type":            {spec.contentType},
			"Cache-Control":           {"no-store"},
			"X-Content-Type-Options":  {"nosniff"},
			"Referrer-Policy":         {"no-referrer"},
			"Permissions-Policy":      {"microphone=(self), camera=()"},
			"Content-Security-Policy": {"default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self' ws: wss:; img-src 'self' data: blob: https:; media-src 'self' data: blob: https:; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"},
		},
		Body: content,
	}, nil
}
