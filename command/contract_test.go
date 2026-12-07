package main

import (
	"encoding/json"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestCommandCodeRegistration(t *testing.T) {
	out, err := handleMethod("plugin.register", nil)
	if err != nil {
		t.Fatal(err)
	}
	reg, ok := out.(map[string]any)
	if !ok || reg["schema_version"] != uint32(pluginabi.SchemaVersion) {
		t.Fatalf("unexpected registration: %#v", out)
	}
	caps, ok := reg["capabilities"].(map[string]any)
	if !ok || caps["executor"] != true || caps["management_api"] != true {
		t.Fatalf("unexpected capabilities: %#v", reg["capabilities"])
	}
	ident, err := handleMethod("auth.identifier", []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	if ident.(map[string]any)["identifier"] != providerID {
		t.Fatalf("unexpected identifier: %#v", ident)
	}
	if _, err := handleMethod("not.a.method", nil); err == nil {
		t.Fatal("unknown method should fail")
	}
}

func TestCommandCodeParseAuth(t *testing.T) {
	resp, err := parseAuth(pluginapi.AuthParseRequest{RawJSON: []byte(`{"type":"commandcode-go","api_key":"user_key","user_name":"Euan"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Handled || resp.Auth.Attributes["api_key"] != "user_key" || resp.Auth.Provider != providerID {
		t.Fatalf("unexpected parse: %+v", resp)
	}
	resp, err = parseAuth(pluginapi.AuthParseRequest{RawJSON: []byte(`{"type":"commandcode","api_key":"k"}`)})
	if err != nil || resp.Handled {
		t.Fatalf("foreign auth should be ignored: %+v %v", resp, err)
	}
}

func TestCommandCodeParseAuthRetainsAliasesAndExcludedModels(t *testing.T) {
	raw := []byte(`{
		"type": "command",
		"api_key": "user_key",
		"user_name": "Euan",
		"disabled": true,
		"prefix": "/cmd/",
		"proxy_url": "http://127.0.0.1:8080",
		"priority": 10,
		"note": "primary go account",
		"excluded_models": ["gpt-5.6-luna", "xai/grok-4.5"],
		"model_aliases": [
			{"name": "deepseek/deepseek-v4-pro", "alias": "ds-pro"}
		]
	}`)
	resp, err := parseAuth(pluginapi.AuthParseRequest{FileName: "command-test.json", RawJSON: raw})
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Handled {
		t.Fatal("expected auth to be handled")
	}
	if resp.Auth.Attributes["auth_kind"] != "oauth" {
		t.Fatalf("auth_kind = %q, want oauth", resp.Auth.Attributes["auth_kind"])
	}
	if !resp.Auth.Disabled {
		t.Fatal("expected Disabled=true to be preserved")
	}
	if resp.Auth.Prefix != "cmd" {
		t.Fatalf("Prefix = %q, want cmd", resp.Auth.Prefix)
	}
	if resp.Auth.ProxyURL != "http://127.0.0.1:8080" {
		t.Fatalf("ProxyURL = %q, want http://127.0.0.1:8080", resp.Auth.ProxyURL)
	}
	for _, key := range []string{"excluded_models", "model_aliases", "priority", "note"} {
		if _, ok := resp.Auth.Metadata[key]; !ok {
			t.Fatalf("Metadata missing %q: %#v", key, resp.Auth.Metadata)
		}
	}
	var stored map[string]any
	if err := json.Unmarshal(resp.Auth.StorageJSON, &stored); err != nil {
		t.Fatalf("StorageJSON invalid: %v", err)
	}
	excluded, ok := stored["excluded_models"].([]any)
	if !ok || len(excluded) != 2 || excluded[0] != "gpt-5.6-luna" || excluded[1] != "xai/grok-4.5" {
		t.Fatalf("StorageJSON excluded_models = %#v, want 2 models", stored["excluded_models"])
	}
	aliases, ok := stored["model_aliases"].([]any)
	if !ok || len(aliases) != 1 {
		t.Fatalf("StorageJSON model_aliases = %#v, want 1 alias", stored["model_aliases"])
	}
	firstAlias, _ := aliases[0].(map[string]any)
	if firstAlias["name"] != "deepseek/deepseek-v4-pro" || firstAlias["alias"] != "ds-pro" {
		t.Fatalf("StorageJSON alias entry = %#v", firstAlias)
	}
	if stored["priority"] != float64(10) || stored["note"] != "primary go account" {
		t.Fatalf("StorageJSON lost metadata fields: %#v", stored)
	}
}

func TestCommandCodeRefreshAuthRetainsMetadataAndAttributes(t *testing.T) {
	storage := []byte(`{"type":"command","api_key":"user_key","excluded_models":["gpt-5.6-luna"],"model_aliases":[{"name":"deepseek/deepseek-v4-pro","alias":"ds-pro"}]}`)
	meta := map[string]any{
		"type":            "command",
		"api_key":         "user_key",
		"disabled":        true,
		"prefix":          "cmd",
		"proxy_url":       "http://127.0.0.1:8080",
		"excluded_models": []any{"gpt-5.6-luna"},
		"model_aliases":   []any{map[string]any{"name": "deepseek/deepseek-v4-pro", "alias": "ds-pro"}},
	}
	resp, err := refreshAuth(pluginapi.AuthRefreshRequest{
		AuthID:       "auth-1",
		AuthProvider: providerID,
		StorageJSON:  storage,
		Metadata:     meta,
		Attributes: map[string]string{
			"api_key":         "user_key",
			"excluded_models": "gpt-5.6-luna",
			"model_aliases":   `[{"name":"deepseek/deepseek-v4-pro","alias":"ds-pro"}]`,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Auth.Attributes["auth_kind"] != "oauth" {
		t.Fatalf("auth_kind = %q, want oauth", resp.Auth.Attributes["auth_kind"])
	}
	if resp.Auth.Attributes["excluded_models"] != "gpt-5.6-luna" {
		t.Fatalf("excluded_models attr lost: %#v", resp.Auth.Attributes)
	}
	if resp.Auth.Attributes["model_aliases"] == "" {
		t.Fatalf("model_aliases attr lost: %#v", resp.Auth.Attributes)
	}
	if !resp.Auth.Disabled || resp.Auth.Prefix != "cmd" || resp.Auth.ProxyURL != "http://127.0.0.1:8080" {
		t.Fatalf("refreshAuth lost auth flags: %+v", resp.Auth)
	}
}
