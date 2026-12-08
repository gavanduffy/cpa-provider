package main

import (
	"strings"
	"testing"
)

func TestAdaptorRegistry(t *testing.T) {
	if _, err := adaptorFor("openai"); err != nil {
		t.Fatalf("openai adaptor missing: %v", err)
	}
	if _, err := adaptorFor("azure"); err != nil {
		t.Fatalf("azure adaptor missing: %v", err)
	}
	if _, err := adaptorFor("OPENAI"); err != nil {
		t.Fatalf("lookup must be case-insensitive: %v", err)
	}
	if _, err := adaptorFor("nonexistent"); err == nil {
		t.Fatal("unknown adaptor should fail")
	} else if !strings.Contains(err.Error(), "openai") || !strings.Contains(err.Error(), "azure") {
		t.Fatalf("error must name supported adaptors: %v", err)
	}
}

func TestAdaptorForCredential(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	a, err := adaptorForCredential(credential{APIKey: "k"})
	if err != nil || a.ID() != "openai" {
		t.Fatalf("default must be openai: %v %v", a, err)
	}
	a, err = adaptorForCredential(credential{APIKey: "k", APIType: "azure"})
	if err != nil || a.ID() != "azure" {
		t.Fatalf("credential api_type must win: %v %v", a, err)
	}
	if _, err := adaptorForCredential(credential{APIKey: "k", APIType: "bogus"}); err == nil {
		t.Fatal("bogus api_type should fail")
	}
}

func TestAzurePaths(t *testing.T) {
	a := azureAdaptor{}
	path, err := a.ChatPath("my-gpt4o")
	if err != nil || path != "/openai/deployments/my-gpt4o/chat/completions?api-version="+azureAPIVersion {
		t.Fatalf("chat path = %q, %v", path, err)
	}
	path, err = a.ImagePath("my-img", true)
	if err != nil || path != "/openai/deployments/my-img/images/edits?api-version="+azureAPIVersion {
		t.Fatalf("edits path = %q, %v", path, err)
	}
	path, err = a.SpeechPath("my-tts")
	if err != nil || !strings.HasSuffix(path, "/audio/speech?api-version="+azureAPIVersion) {
		t.Fatalf("speech path = %q, %v", path, err)
	}
	path, err = a.TranscriptionsPath("my-stt")
	if err != nil || !strings.HasSuffix(path, "/audio/transcriptions?api-version="+azureAPIVersion) {
		t.Fatalf("transcriptions path = %q, %v", path, err)
	}
	// Prefix stripping neutralizes path traversal: only the last segment survives.
	path, err = a.ChatPath("openextra/../../escape")
	if err != nil || !strings.Contains(path, "/deployments/escape/") {
		t.Fatalf("prefix must be stripped: %q, %v", path, err)
	}
	if _, err := a.ChatPath(""); err == nil {
		t.Fatal("empty deployment must fail")
	}
	if _, err := a.ChatPath("has space"); err == nil {
		t.Fatal("whitespace deployment must fail")
	}
}

func TestAzureHeaders(t *testing.T) {
	h := azureAdaptor{}.Headers(credential{APIKey: "secret"})
	if h["api-key"] != "secret" {
		t.Fatalf("azure must use api-key header: %v", h)
	}
	if _, ok := h["Authorization"]; ok {
		t.Fatalf("azure must not send bearer auth: %v", h)
	}
}

func TestAzurePrepareChatSetsDeployment(t *testing.T) {
	raw, err := azureAdaptor{}.PrepareChat([]byte(`{"messages":[]}`), "openextra/my-gpt4o")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"model":"my-gpt4o"`) {
		t.Fatalf("deployment not stamped: %s", raw)
	}
}
