package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"strings"
	"testing"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func buildTestAudioMultipart(t *testing.T, model, language, content string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if model != "" {
		_ = w.WriteField("model", model)
	}
	if language != "" {
		_ = w.WriteField("language", language)
	}
	part, err := w.CreateFormFile("file", "sample.wav")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte(content))
	_ = w.Close()
	return buf.Bytes(), w.FormDataContentType()
}

func TestAllSpeechAdaptorsRegistered(t *testing.T) {
	expected := []string{
		"openai", "azure", "mistral", "fish", "breeze", "elevenlabs",
		"deepgram", "cartesia", "assemblyai", "groq", "gemini", "xai",
		"kokoro", "siliconflow", "deepinfra", "together",
	}
	for _, id := range expected {
		a, err := adaptorFor(id)
		if err != nil {
			t.Fatalf("adaptor %q missing: %v", id, err)
		}
		meta := describeAdaptor(a)
		if meta.ID != id || meta.DefaultBaseURL == "" {
			t.Fatalf("adaptor %q has incomplete metadata: %+v", id, meta)
		}
	}
}

func TestFishAudioTTSAndASR(t *testing.T) {
	a, _ := adaptorFor("fish")
	c := credential{APIKey: "fish-key", APIType: "fish", BaseURL: "https://api.fish.audio"}

	// TTS: model in HTTP header, reference_id + prosody in JSON body
	plan, err := buildSpeechPlan(a, c, []byte(`{"input":"hello fish","voice":"933563129e564b19a115bedd57b7406a","response_format":"wav","speed":1.15}`), "s3-pro")
	if err != nil {
		t.Fatalf("Fish buildSpeechPlan: %v", err)
	}
	if plan.Path != "/v1/tts" {
		t.Fatalf("Fish path = %q", plan.Path)
	}
	if plan.Headers["model"] != "s3-pro" {
		t.Fatalf("Fish model header = %q, want s3-pro", plan.Headers["model"])
	}
	var doc map[string]any
	if err := json.Unmarshal(plan.Body, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["text"] != "hello fish" || doc["reference_id"] != "933563129e564b19a115bedd57b7406a" || doc["format"] != "wav" {
		t.Fatalf("Fish TTS body wrong: %v", doc)
	}

	// Generic OpenAI voice name must NOT be sent as a bogus reference_id
	plan2, err := buildSpeechPlan(a, c, []byte(`{"input":"hello","voice":"alloy"}`), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plan2.Body), "reference_id") {
		t.Fatalf("generic placeholder voice leaked into Fish reference_id: %s", plan2.Body)
	}

	// ASR: multipart field renamed to "audio" + model header
	rawMP, ct := buildTestAudioMultipart(t, "transcribe-2-pro", "en", "fake-wav-bytes")
	sttPlan, err := buildTranscriptionPlan(a, c, rawMP, ct, "transcribe-2-pro")
	if err != nil {
		t.Fatalf("Fish buildTranscriptionPlan: %v", err)
	}
	if sttPlan.Path != "/v1/asr" || sttPlan.Headers["model"] != "transcribe-2-pro" {
		t.Fatalf("Fish ASR plan wrong: path=%q headers=%v", sttPlan.Path, sttPlan.Headers)
	}
	if !strings.Contains(string(sttPlan.Body), `name="audio"`) {
		t.Fatalf("Fish ASR must use 'audio' multipart field: %s", sttPlan.Body)
	}
}

func TestBreezeTTSAndHeaders(t *testing.T) {
	a, _ := adaptorFor("breeze")
	c := credential{APIKey: "brz_secret", APIType: "breeze", BaseURL: "https://api.breeze.blue"}

	h := a.Headers(c)
	if h["xi-api-key"] != "brz_secret" {
		t.Fatalf("Breeze must use xi-api-key header: %v", h)
	}
	plan, err := buildSpeechPlan(a, c, []byte(`{"input":"hello breeze","voice":"voc_abc123","response_format":"flac"}`), "breeze-tts-2")
	if err != nil {
		t.Fatalf("Breeze buildSpeechPlan: %v", err)
	}
	if plan.Path != "/v1/text-to-speech/voc_abc123?output_format=flac" {
		t.Fatalf("Breeze path = %q", plan.Path)
	}
	if !strings.Contains(string(plan.Body), `"model_id":"breeze-tts-2"`) || !strings.Contains(string(plan.Body), `"text":"hello breeze"`) {
		t.Fatalf("Breeze body = %s", plan.Body)
	}
}

func TestElevenLabsTTSAndScribeSTT(t *testing.T) {
	a, _ := adaptorFor("elevenlabs")
	c := credential{APIKey: "sk_el", APIType: "elevenlabs", BaseURL: "https://api.elevenlabs.io"}

	if a.Headers(c)["xi-api-key"] != "sk_el" {
		t.Fatalf("ElevenLabs must use xi-api-key header")
	}
	plan, err := buildSpeechPlan(a, c, []byte(`{"input":"hi","voice":"rachel","response_format":"mp3"}`), "eleven_v3")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(plan.Path, "/v1/text-to-speech/21m00Tcm4TlvDq8ikWAM?output_format=mp3_44100_128") {
		t.Fatalf("ElevenLabs path = %q", plan.Path)
	}
	if !strings.Contains(string(plan.Body), `"model_id":"eleven_v3"`) {
		t.Fatalf("ElevenLabs body = %s", plan.Body)
	}

	rawMP, ct := buildTestAudioMultipart(t, "scribe_v2", "en", "fake-wav")
	sttPlan, err := buildTranscriptionPlan(a, c, rawMP, ct, "scribe_v2")
	if err != nil {
		t.Fatal(err)
	}
	if sttPlan.Path != "/v1/speech-to-text" || !strings.Contains(string(sttPlan.Body), `name="model_id"`) {
		t.Fatalf("ElevenLabs Scribe plan wrong: path=%q", sttPlan.Path)
	}
}

func TestDeepgramTTSAndNormalizedSTT(t *testing.T) {
	a, _ := adaptorFor("deepgram")
	c := credential{APIKey: "dg-key", APIType: "deepgram", BaseURL: "https://api.deepgram.com"}

	if a.Headers(c)["Authorization"] != "Token dg-key" {
		t.Fatalf("Deepgram must use Authorization: Token <key>")
	}
	plan, err := buildSpeechPlan(a, c, []byte(`{"input":"hello deepgram","voice":"aura-2-apollo-en","response_format":"mp3"}`), "aura-2-thalia-en")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.Path, "model=aura-2-apollo-en") || !strings.Contains(plan.Path, "encoding=mp3") {
		t.Fatalf("Deepgram TTS path = %q", plan.Path)
	}
	if string(plan.Body) != `{"text":"hello deepgram"}` {
		t.Fatalf("Deepgram TTS body = %s", plan.Body)
	}

	rawMP, ct := buildTestAudioMultipart(t, "nova-3", "en", "raw-audio-payload")
	sttPlan, err := buildTranscriptionPlan(a, c, rawMP, ct, "nova-3")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sttPlan.Path, "/v1/listen?") || string(sttPlan.Body) != "raw-audio-payload" {
		t.Fatalf("Deepgram STT must send raw audio bytes: path=%q body=%q", sttPlan.Path, sttPlan.Body)
	}
	norm := normalizeTranscription(a, []byte(`{"results":{"channels":[{"alternatives":[{"transcript":"hello world","confidence":0.99}]}]}}`))
	var parsed map[string]any
	if err := json.Unmarshal(norm, &parsed); err != nil || parsed["text"] != "hello world" {
		t.Fatalf("Deepgram normalization failed: %s", norm)
	}
}

func TestCartesiaTTSAndSTT(t *testing.T) {
	a, _ := adaptorFor("cartesia")
	c := credential{APIKey: "cart-key", APIType: "cartesia", BaseURL: "https://api.cartesia.ai"}

	h := a.Headers(c)
	if h["X-API-Key"] != "cart-key" || h["Cartesia-Version"] != cartesiaAPIVersion {
		t.Fatalf("Cartesia headers wrong: %v", h)
	}
	plan, err := buildSpeechPlan(a, c, []byte(`{"input":"hello sonic","response_format":"wav"}`), "sonic-3")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Path != "/tts/bytes" || !strings.Contains(string(plan.Body), `"transcript":"hello sonic"`) || !strings.Contains(string(plan.Body), `"model_id":"sonic-3"`) {
		t.Fatalf("Cartesia TTS plan wrong: %q %s", plan.Path, plan.Body)
	}
}

func TestKokoroAllowsEmptyAPIKeyAndDefaultsBaseURL(t *testing.T) {
	resp, err := parseAuth(pluginapi.AuthParseRequest{
		RawJSON: []byte(`{"type":"openextra","api_type":"kokoro","label":"local-kokoro"}`),
	})
	if err != nil {
		t.Fatalf("kokoro without api_key should succeed: %v", err)
	}
	if !resp.Handled || resp.Auth.Attributes["base_url"] != "http://127.0.0.1:8880" {
		t.Fatalf("unexpected kokoro parse: %+v", resp.Auth.Attributes)
	}
}

func TestExecutorSpeechUsesPerCredentialSpeechModelAndFishHeader(t *testing.T) {
	if err := configure(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configure(nil) })
	cred := []byte(`{"type":"openextra","api_type":"fish","api_key":"fk","speech_model":"drama-3"}`)
	plan, err := prepareRequest(pluginapi.ExecutorRequest{
		Model:       "grok-tts",
		Format:      "openai-speech",
		StorageJSON: cred,
		Payload:     []byte(`{"text":"hello","voice_id":"ara"}`),
	}, false)
	if err != nil {
		t.Fatalf("prepareRequest: %v", err)
	}
	if plan.HTTP.URL != "https://api.fish.audio/v1/tts" {
		t.Fatalf("URL = %q", plan.HTTP.URL)
	}
	if plan.HTTP.Headers.Get("model") != "drama-3" {
		t.Fatalf("Fish model header = %q, want drama-3", plan.HTTP.Headers.Get("model"))
	}
}

type sequenceSender struct {
	reqs  []pluginapi.HTTPRequest
	resps []pluginapi.HTTPResponse
}

func (s *sequenceSender) Do(req pluginapi.HTTPRequest) (pluginapi.HTTPResponse, error) {
	idx := len(s.reqs)
	s.reqs = append(s.reqs, req)
	if idx < len(s.resps) {
		return s.resps[idx], nil
	}
	return pluginapi.HTTPResponse{StatusCode: 500}, nil
}

func TestAssemblyAIUploadCreatePollFlow(t *testing.T) {
	prevInterval := assemblyAIPollInterval
	assemblyAIPollInterval = time.Millisecond
	t.Cleanup(func() { assemblyAIPollInterval = prevInterval })

	a, err := adaptorFor("assemblyai")
	if err != nil {
		t.Fatal(err)
	}
	c := credential{APIKey: "aai-secret", APIType: "assemblyai", BaseURL: "https://api.assemblyai.com"}
	if a.Headers(c)["Authorization"] != "aai-secret" {
		t.Fatalf("AssemblyAI must send bare Authorization header, got %q", a.Headers(c)["Authorization"])
	}
	if _, err := a.SpeechPath("universal"); err == nil {
		t.Fatal("AssemblyAI TTS must be unsupported")
	}

	rawMP, ct := buildTestAudioMultipart(t, "slam-1", "en", "audio-bytes")
	sender := &sequenceSender{
		resps: []pluginapi.HTTPResponse{
			okJSON(`{"upload_url":"https://cdn.assemblyai.com/upload/123"}`),
			okJSON(`{"id":"tx-99","status":"queued"}`),
			okJSON(`{"id":"tx-99","status":"processing"}`),
			okJSON(`{"id":"tx-99","status":"completed","text":"hello from assemblyai"}`),
		},
	}
	execSTT, ok := a.(TranscriptionExecutor)
	if !ok {
		t.Fatal("assemblyai must implement TranscriptionExecutor")
	}
	out, err := execSTT.ExecuteTranscription(c, rawMP, ct, "slam-1", sender)
	if err != nil {
		t.Fatalf("ExecuteTranscription: %v", err)
	}
	if len(sender.reqs) != 4 {
		t.Fatalf("expected 4 HTTP calls (upload, create, 2 polls), got %d", len(sender.reqs))
	}
	if sender.reqs[0].URL != "https://api.assemblyai.com/v2/upload" || string(sender.reqs[0].Body) != "audio-bytes" {
		t.Fatalf("upload call wrong: %+v", sender.reqs[0])
	}
	if sender.reqs[1].URL != "https://api.assemblyai.com/v2/transcript" || !strings.Contains(string(sender.reqs[1].Body), `"speech_model":"slam-1"`) {
		t.Fatalf("create call wrong: %s %s", sender.reqs[1].URL, sender.reqs[1].Body)
	}
	if sender.reqs[3].URL != "https://api.assemblyai.com/v2/transcript/tx-99" {
		t.Fatalf("poll URL wrong: %s", sender.reqs[3].URL)
	}
	var parsed map[string]any
	if err := json.Unmarshal(out, &parsed); err != nil || parsed["text"] != "hello from assemblyai" {
		t.Fatalf("normalized output wrong: %s", out)
	}
}

func TestGeminiTTSAndSTT(t *testing.T) {
	a, err := adaptorFor("gemini")
	if err != nil {
		t.Fatal(err)
	}
	c := credential{APIKey: "AIza-test", APIType: "gemini", BaseURL: "https://generativelanguage.googleapis.com"}
	if a.Headers(c)["x-goog-api-key"] != "AIza-test" {
		t.Fatalf("Gemini must use x-goog-api-key header: %v", a.Headers(c))
	}

	// TTS request build
	plan, err := buildSpeechPlan(a, c, []byte(`{"input":"hello gemini","voice":"alloy"}`), "gemini-2.5-flash-preview-tts")
	if err != nil {
		t.Fatalf("Gemini buildSpeechPlan: %v", err)
	}
	if plan.Path != "/v1beta/models/gemini-2.5-flash-preview-tts:generateContent" {
		t.Fatalf("Gemini TTS path = %q", plan.Path)
	}
	if !strings.Contains(string(plan.Body), `"voiceName":"Kore"`) || !strings.Contains(string(plan.Body), `"responseModalities":["AUDIO"]`) {
		t.Fatalf("Gemini TTS body wrong: %s", plan.Body)
	}

	// TTS PCM16 -> WAV response normalization
	fakePCM := []byte{0x01, 0x02, 0x03, 0x04}
	geminiResp := `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"audio/L16;codec=pcm;rate=24000","data":"` + base64.StdEncoding.EncodeToString(fakePCM) + `"}}]}}]}`
	wav, outCT, err := normalizeSpeech(a, []byte(geminiResp), "application/json")
	if err != nil {
		t.Fatalf("Gemini normalizeSpeech: %v", err)
	}
	if outCT != "audio/wav" || len(wav) != 44+len(fakePCM) || string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		t.Fatalf("expected valid WAV container, got ct=%q len=%d header=%q", outCT, len(wav), string(wav[:12]))
	}

	// STT request + response normalization
	rawMP, ct := buildTestAudioMultipart(t, "gemini-2.5-flash", "en", "fake-audio")
	sttPlan, err := buildTranscriptionPlan(a, c, rawMP, ct, "gemini-2.5-flash")
	if err != nil {
		t.Fatalf("Gemini buildTranscriptionPlan: %v", err)
	}
	if sttPlan.Path != "/v1beta/models/gemini-2.5-flash:generateContent" || !strings.Contains(string(sttPlan.Body), `"inlineData"`) {
		t.Fatalf("Gemini STT plan wrong: %q %s", sttPlan.Path, sttPlan.Body)
	}
	normSTT := normalizeTranscription(a, []byte(`{"candidates":[{"content":{"parts":[{"text":"transcribed by gemini"}]}}]}`))
	var parsed map[string]any
	if err := json.Unmarshal(normSTT, &parsed); err != nil || parsed["text"] != "transcribed by gemini" {
		t.Fatalf("Gemini STT normalization wrong: %s", normSTT)
	}
}

func TestXAINativeSpeechPayload(t *testing.T) {
	a, _ := adaptorFor("xai")
	c := credential{APIKey: "xai-key", APIType: "xai", BaseURL: "https://api.x.ai"}
	plan, err := buildSpeechPlan(a, c, []byte(`{"input":"hello grok","voice":"rex","response_format":"mp3"}`), "grok-tts")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Path != "/v1/tts" || !strings.Contains(string(plan.Body), `"voice_id":"rex"`) || !strings.Contains(string(plan.Body), `"codec":"mp3"`) {
		t.Fatalf("xAI speech plan wrong: %q %s", plan.Path, plan.Body)
	}
}
