package main

import (
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func openAI() Adaptor { return openAIAdaptor{} }

func TestSpeechVoiceReverseMap(t *testing.T) {
	cases := map[string]string{
		"ara": "alloy", "orion": "ash", "luna": "ballad", "celeste": "coral",
		"rex": "echo", "sal": "fable", "leo": "onyx", "eve": "nova",
		"iris": "sage", "aurora": "shimmer", "lumen": "verse",
	}
	for grok, openai := range cases {
		if got := openAIVoice(grok); got != openai {
			t.Fatalf("openAIVoice(%q) = %q, want %q", grok, got, openai)
		}
	}
	if got := openAIVoice(""); got != "alloy" {
		t.Fatalf("empty voice = %q, want alloy", got)
	}
	if got := openAIVoice("my-custom-voice"); got != "my-custom-voice" {
		t.Fatalf("custom voice must pass through, got %q", got)
	}
}

func TestSpeechUpstreamBodyShapes(t *testing.T) {
	raw, err := openAI().PrepareSpeech([]byte(`{"input":"hi","voice":"shimmer","response_format":"wav","speed":1.2}`), "tts-1")
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, want := range []string{`"model":"tts-1"`, `"input":"hi"`, `"voice":"shimmer"`, `"response_format":"wav"`, `"speed":1.2`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in %s", want, body)
		}
	}
	raw, err = openAI().PrepareSpeech([]byte(`{"text":"hi","voice_id":"eve","output_format":{"codec":"wav","sample_rate":24000}}`), "tts-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"response_format":"wav"`) || !strings.Contains(string(raw), `"voice":"nova"`) {
		t.Fatalf("xAI reshape wrong: %s", raw)
	}
	if _, err := openAI().PrepareSpeech([]byte(`{"text":""}`), "tts-1"); err == nil {
		t.Fatal("empty input should fail")
	}
}

func TestImageIsEdits(t *testing.T) {
	if imageIsEdits([]byte(`{"prompt":"cat"}`)) {
		t.Fatal("plain generation detected as edits")
	}
	if !imageIsEdits([]byte(`{"prompt":"cat","image":"b64"}`)) {
		t.Fatal("JSON with image must be edits")
	}
	// Multipart uploads are never valid JSON; they are always edits.
	if !imageIsEdits([]byte("--boundary\r\nContent-Disposition: form-data")) {
		t.Fatal("multipart must be edits")
	}
	if imageIsEdits([]byte(`{"prompt":"cat","image":null}`)) {
		t.Fatal("null image must be a generation")
	}
}

func TestImageUpstreamBodyStampsModel(t *testing.T) {
	raw, contentType, err := openAI().PrepareImage([]byte(`{"prompt":"cat","stream":true}`), "openextra/gpt-image-1", "application/json", false)
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "application/json" {
		t.Fatalf("content type = %q", contentType)
	}
	if !strings.Contains(string(raw), `"model":"gpt-image-1"`) || strings.Contains(string(raw), "stream") {
		t.Fatalf("bad stamped body: %s", raw)
	}
	raw, _, err = openAI().PrepareImage([]byte(`{"prompt":"cat"}`), "openextra/gpt-image-1", "application/json", true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"stream":true`) {
		t.Fatalf("stream flag must survive for streaming images: %s", raw)
	}
}

func TestClassifyModel(t *testing.T) {
	cases := map[string]string{
		"gpt-4o-mini": "chat", "gpt-image-1": modelTypeImage, "gpt-image-1.5": modelTypeImage,
		"dall-e-3": modelTypeImage, "tts-1": modelTypeAudio, "tts-1-hd": modelTypeAudio,
		"gpt-4o-mini-tts": modelTypeAudio, "whisper-1": modelTypeAudio,
		"gpt-4o-mini-transcribe": modelTypeAudio, "openextra/tts-1": modelTypeAudio,
	}
	for id, want := range cases {
		if got := openAI().ClassifyModel(id); got != want {
			t.Fatalf("ClassifyModel(%q) = %q, want %q", id, got, want)
		}
	}
	a := openAI()
	for _, id := range []string{"tts-1", "tts-1-hd", "gpt-4o-mini-tts", "grok-tts"} {
		if !claimableSpeechIDs(a, id) {
			t.Fatalf("%q should be claimable", id)
		}
	}
	if claimableSpeechIDs(a, "whisper-1") || claimableSpeechIDs(a, "gpt-4o-mini") {
		t.Fatal("whisper/chat models must not be speech-claimable")
	}
}

func TestStaticModelsGatedByClaim(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	ids := modelIDs(staticModels())
	for _, id := range []string{"tts-1", "grok-tts"} {
		if ids[id] {
			t.Fatalf("%q must not be registered without claim_speech_models", id)
		}
	}
	if !ids["gpt-image-1"] || !ids["whisper-1"] {
		t.Fatalf("image/stt models must always register: %v", ids)
	}
	if err := configure([]byte("claim_speech_models: true\n")); err != nil {
		t.Fatal(err)
	}
	ids = modelIDs(staticModels())
	for _, id := range []string{"tts-1", "tts-1-hd", "gpt-4o-mini-tts", "grok-tts"} {
		if !ids[id] {
			t.Fatalf("%q must be registered with claim_speech_models", id)
		}
	}
	imageTyped := false
	for _, m := range staticModels().Models {
		if m.ID == "gpt-image-1" && m.Type == modelTypeImage {
			imageTyped = true
		}
	}
	if !imageTyped {
		t.Fatal("gpt-image-1 must carry the openai-image registry type")
	}
}

func TestWrapJSONSSE(t *testing.T) {
	frames := string(wrapJSONSSE([]byte(`{"data":[{"b64_json":"x"}]}`)))
	if !strings.HasPrefix(frames, "data: {") || !strings.HasSuffix(frames, "data: [DONE]\n\n") {
		t.Fatalf("bad SSE framing: %q", frames)
	}
}

func modelIDs(resp pluginapi.ModelResponse) map[string]bool {
	ids := map[string]bool{}
	for _, m := range resp.Models {
		ids[m.ID] = true
	}
	return ids
}
