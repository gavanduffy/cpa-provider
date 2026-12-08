package main

import (
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestOpenExtraRegistration(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	out, err := handleMethod("plugin.register", nil)
	if err != nil {
		t.Fatal(err)
	}
	reg, ok := out.(map[string]any)
	if !ok || reg["schema_version"] != uint32(pluginabi.SchemaVersion) {
		t.Fatalf("unexpected registration: %#v", out)
	}
	caps, ok := reg["capabilities"].(map[string]any)
	if !ok || caps["executor"] != true || caps["auth_provider"] != true {
		t.Fatalf("unexpected capabilities: %#v", reg["capabilities"])
	}
	for _, key := range []string{"executor_input_formats", "executor_output_formats"} {
		formats, ok := caps[key].([]string)
		if !ok {
			t.Fatalf("capability %s missing", key)
		}
		want := map[string]bool{"openai": false, "openai-image": false, "openai-speech": false}
		for _, f := range formats {
			want[f] = true
		}
		for f, seen := range want {
			if !seen {
				t.Fatalf("capability %s lacks format %q: %v", key, f, formats)
			}
		}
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

func TestOpenExtraParseAuth(t *testing.T) {
	resp, err := parseAuth(pluginapi.AuthParseRequest{RawJSON: []byte(`{"type":"openextra","api_key":"k","base_url":"https://example.com","label":"work"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Handled || resp.Auth.Attributes["api_key"] != "k" || resp.Auth.Provider != providerID {
		t.Fatalf("unexpected parse: %+v", resp)
	}
	if resp.Auth.Attributes["base_url"] != "https://example.com" {
		t.Fatalf("base_url lost: %+v", resp.Auth.Attributes)
	}
	resp, err = parseAuth(pluginapi.AuthParseRequest{RawJSON: []byte(`{"type":"other","api_key":"k"}`)})
	if err != nil || resp.Handled {
		t.Fatalf("foreign auth should be ignored: %+v %v", resp, err)
	}
	if _, err := parseAuth(pluginapi.AuthParseRequest{Provider: providerID, RawJSON: []byte(`{"type":"openextra"}`)}); err == nil {
		t.Fatal("missing key should fail")
	}
}

func TestOpenExtraRefreshKeepsCredential(t *testing.T) {
	resp, err := refreshAuth(pluginapi.AuthRefreshRequest{
		AuthProvider: providerID, AuthID: "id",
		StorageJSON: []byte(`{"type":"openextra","api_key":"k","base_url":"https://example.com"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Auth.Attributes["api_key"] != "k" || resp.Auth.Attributes["base_url"] != "https://example.com" {
		t.Fatalf("unexpected refresh: %+v", resp.Auth.Attributes)
	}
}
