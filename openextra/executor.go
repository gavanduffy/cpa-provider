package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

// Entry protocols CPA hands this executor. "openai" is chat completions;
// the media protocols arrive when the matching endpoint routes to a model
// this plugin registered.
const (
	formatChat   = "openai"
	formatImage  = "openai-image"
	formatSpeech = "openai-speech"
)

type credentialGate struct {
	cond   *sync.Cond
	active int
}

var gateMu sync.Mutex
var gates = map[string]*credentialGate{}

func acquire(id string) func() {
	gateMu.Lock()
	g := gates[id]
	if g == nil {
		g = &credentialGate{cond: sync.NewCond(&gateMu)}
		gates[id] = g
	}
	limit := getConfig().MaxConcurrency
	for g.active >= limit {
		g.cond.Wait()
	}
	g.active++
	gateMu.Unlock()
	return func() {
		gateMu.Lock()
		g.active--
		g.cond.Broadcast()
		gateMu.Unlock()
	}
}

type requestPlan struct {
	HTTP  pluginapi.HTTPRequest
	Model string
	Cred  credential
	Kind  string
}

func executorFormat(req pluginapi.ExecutorRequest) string {
	return strings.ToLower(strings.TrimSpace(req.Format))
}

func jsonHeaders(a Adaptor, c credential) http.Header {
	h := adaptorHeaders(a, c)
	h.Set("Content-Type", "application/json")
	return h
}

// prepareRequest maps one CPA execution onto an upstream call through the
// credential's adaptor. The host tells media requests apart by format: chat
// arrives as "openai", images as "openai-image" and speech as
// "openai-speech".
func prepareRequest(req pluginapi.ExecutorRequest, stream bool) (requestPlan, error) {
	var plan requestPlan
	c, err := readCredential(req.StorageJSON, req.AuthAttributes)
	if err != nil {
		return plan, pluginabi.NewError("invalid_auth", "invalid OpenExtra credential", 401)
	}
	a, err := adaptorForCredential(c)
	if err != nil {
		return plan, err
	}
	model := stripModelPrefix(req.Model)
	if model == "" {
		return plan, pluginabi.NewError("invalid_request", "model is required", 400)
	}
	kind := executorFormat(req)
	if kind == "" {
		kind = formatChat
	}
	headers := jsonHeaders(a, c)
	switch kind {
	case formatChat:
		body, err := a.PrepareChat(req.Payload, model)
		if err != nil {
			return plan, err
		}
		body, err = setStreamFlag(body, stream)
		if err != nil {
			return plan, err
		}
		defaultPath, err := a.ChatPath(model)
		if err != nil {
			return plan, err
		}
		path, err := resolveEndpoint(c, EndpointChat, defaultPath)
		if err != nil {
			return plan, err
		}
		if stream {
			headers.Set("Accept", "text/event-stream")
			headers.Set("Cache-Control", "no-cache")
		}
		plan = requestPlan{HTTP: pluginapi.HTTPRequest{
			Method: http.MethodPost, URL: c.apiBase() + path,
			Headers: headers, Body: body,
		}, Model: model, Cred: c, Kind: kind}
	case formatImage:
		edits := imageIsEdits(req.Payload)
		body, outType, err := a.PrepareImage(req.Payload, model, req.Headers.Get("Content-Type"), stream)
		if err != nil {
			return plan, err
		}
		defaultPath, err := a.ImagePath(model, edits)
		if err != nil {
			return plan, err
		}
		key := EndpointImages
		if edits {
			key = EndpointImagesEdits
		}
		path, err := resolveEndpoint(c, key, defaultPath)
		if err != nil {
			return plan, err
		}
		headers.Set("Content-Type", outType)
		if stream {
			headers.Set("Accept", "text/event-stream")
		}
		plan = requestPlan{HTTP: pluginapi.HTTPRequest{
			Method: http.MethodPost, URL: c.apiBase() + path,
			Headers: headers, Body: body,
		}, Model: model, Cred: c, Kind: kind}
	case formatSpeech:
		if stream {
			return plan, pluginabi.NewError("not_supported", "OpenExtra speech streaming is not supported", http.StatusNotImplemented)
		}
		speechModel := firstNonEmpty(c.SpeechModel, getConfig().SpeechModel)
		speechPlan, err := buildSpeechPlan(a, c, req.Payload, speechModel)
		if err != nil {
			return plan, err
		}
		speechHeaders := adaptorHeaders(a, c)
		speechHeaders.Set("Content-Type", firstNonEmpty(speechPlan.ContentType, "application/json"))
		for k, v := range speechPlan.Headers {
			speechHeaders.Set(k, v)
		}
		plan = requestPlan{HTTP: pluginapi.HTTPRequest{
			Method: http.MethodPost, URL: c.apiBase() + speechPlan.Path,
			Headers: speechHeaders, Body: speechPlan.Body,
		}, Model: speechModel, Cred: c, Kind: kind}
	default:
		return plan, pluginabi.NewError("invalid_request", "unsupported execution format", 400)
	}
	return plan, nil
}

// setStreamFlag stamps the stream member onto a JSON payload.
func setStreamFlag(payload []byte, stream bool) ([]byte, error) {
	var doc map[string]any
	if err := json.Unmarshal(payload, &doc); err != nil {
		return nil, pluginabi.NewError("invalid_request", "invalid request payload", 400)
	}
	doc["stream"] = stream
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, pluginabi.NewError("invalid_request", "cannot encode request payload", 400)
	}
	return raw, nil
}

func execute(req pluginapi.ExecutorRequest, sender httpSender) (pluginapi.ExecutorResponse, error) {
	plan, err := prepareRequest(req, false)
	if err != nil {
		return pluginapi.ExecutorResponse{}, err
	}
	a, err := adaptorForCredential(plan.Cred)
	if err != nil {
		return pluginapi.ExecutorResponse{}, err
	}
	release := acquire(req.AuthID)
	defer release()
	resp, err := sender.Do(plan.HTTP)
	if err != nil {
		return pluginapi.ExecutorResponse{}, pluginabi.NewError("transport_error", "upstream transport failed", 503)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return pluginapi.ExecutorResponse{}, a.MapError(resp.StatusCode, resp.Body)
	}
	contentType := resp.Headers.Get("Content-Type")
	if plan.Kind == formatChat {
		if strings.Contains(strings.ToLower(contentType), "text/event-stream") || bytes.Contains(resp.Body, []byte("data:")) {
			return pluginapi.ExecutorResponse{}, pluginabi.NewError("upstream_error", "upstream streamed a non-streaming answer", 502)
		}
		return pluginapi.ExecutorResponse{
			Payload:  bytes.Clone(resp.Body),
			Headers:  http.Header{"Content-Type": {"application/json"}},
			Metadata: map[string]any{"upstream_host": "openai-compatible", "upstream_model": plan.Model},
		}, nil
	}
	outPayload := bytes.Clone(resp.Body)
	if plan.Kind == formatSpeech {
		var normErr error
		outPayload, contentType, normErr = normalizeSpeech(a, resp.Body, contentType)
		if normErr != nil {
			return pluginapi.ExecutorResponse{}, normErr
		}
	}
	outHeaders := http.Header{}
	if contentType != "" {
		outHeaders.Set("Content-Type", contentType)
	} else if plan.Kind == formatSpeech {
		outHeaders.Set("Content-Type", "audio/mpeg")
	} else {
		outHeaders.Set("Content-Type", "application/json")
	}
	return pluginapi.ExecutorResponse{
		Payload:  outPayload,
		Headers:  outHeaders,
		Metadata: map[string]any{"upstream_host": "openai-compatible", "upstream_model": plan.Model},
	}, nil
}

type hostStreamResponse struct {
	StatusCode int         `json:"status_code"`
	Headers    http.Header `json:"headers"`
	StreamID   string      `json:"stream_id"`
}

type hostReadResponse struct {
	Payload []byte `json:"payload"`
	Error   string `json:"error"`
	Done    bool   `json:"done"`
}

func readHostStream(id string) (hostReadResponse, error) {
	var r hostReadResponse
	if err := hostRPC("host.http.stream_read", map[string]any{"stream_id": id}, &r); err != nil {
		return r, errors.New("upstream stream read failed")
	}
	if r.Error != "" {
		return r, errors.New("upstream stream failed")
	}
	return r, nil
}

func closeHostStream(id string) {
	_ = hostRPC("host.http.stream_close", map[string]any{"stream_id": id}, nil)
}

func emitStreamChunk(id string, payload []byte) error {
	return hostRPC("host.stream.emit", map[string]any{"stream_id": id, "payload": payload}, nil)
}

func closeStream(id, message string) {
	_ = hostRPC("host.stream.close", map[string]any{"stream_id": id, "error": message}, nil)
}

func readWholeStream(id string) ([]byte, error) {
	defer closeHostStream(id)
	var out []byte
	for {
		r, err := readHostStream(id)
		if err != nil {
			return nil, err
		}
		out = append(out, r.Payload...)
		if len(out) > 4<<20 {
			return nil, errors.New("upstream error body too large")
		}
		if r.Done {
			return out, nil
		}
	}
}

func openUpstreamStream(plan requestPlan, callbackID string) (hostStreamResponse, error) {
	var response hostStreamResponse
	err := hostRPC("host.http.do_stream", map[string]any{"host_callback_id": callbackID, "request": plan.HTTP}, &response)
	return response, err
}

// executeStream relays the upstream's SSE bytes to the client unchanged.
// Compatible upstreams already emit OpenAI-shaped events for chat and image
// streams, so no translation is needed; the relay only guarantees a terminal
// [DONE]. When the upstream ignores the stream flag and answers with plain
// JSON, an image answer is framed as a single SSE event so stream:true
// callers still get a usable stream.
func executeStream(req pluginapi.ExecutorRequest, callbackID, streamID string, sender httpSender) (map[string]any, error) {
	if streamID == "" {
		return nil, pluginabi.NewError("invalid_request", "stream ID required", 400)
	}
	plan, err := prepareRequest(req, true)
	if err != nil {
		return nil, err
	}
	if plan.Kind != formatChat && plan.Kind != formatImage {
		return nil, pluginabi.NewError("not_supported", "OpenExtra streaming supports chat and image completions", http.StatusNotImplemented)
	}
	a, err := adaptorForCredential(plan.Cred)
	if err != nil {
		return nil, err
	}
	release := acquire(req.AuthID)
	response, err := openUpstreamStream(plan, callbackID)
	if err != nil {
		release()
		return nil, pluginabi.NewError("transport_error", "upstream stream failed", 503)
	}
	if response.StreamID == "" {
		release()
		return nil, pluginabi.NewError("transport_error", "upstream stream unavailable", 503)
	}
	contentType := strings.ToLower(response.Headers.Get("Content-Type"))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		raw, readErr := readWholeStream(response.StreamID)
		release()
		if readErr != nil {
			return nil, pluginabi.NewError("transport_error", "upstream stream failed", 503)
		}
		return nil, a.MapError(response.StatusCode, raw)
	}
	if plan.Kind == formatImage && strings.Contains(contentType, "application/json") {
		raw, readErr := readWholeStream(response.StreamID)
		release()
		if readErr != nil {
			return nil, pluginabi.NewError("transport_error", "upstream stream failed", 503)
		}
		pump := &replayPump{target: streamID, payload: wrapJSONSSE(raw)}
		go pump.run()
		return map[string]any{"headers": response.Headers}, nil
	}
	pump := &relayPump{source: response.StreamID, target: streamID}
	go func() {
		defer release()
		defer closeHostStream(pump.source)
		pump.run()
	}()
	return map[string]any{"headers": response.Headers}, nil
}

// replayPump emits one pre-built payload and closes the stream. It serves
// upstreams that answer stream:true image calls with plain JSON.
type replayPump struct {
	target  string
	payload []byte
	done    bool
}

func (p *replayPump) run() {
	if len(p.payload) > 0 {
		if emitStreamChunk(p.target, p.payload) != nil {
			closeStream(p.target, "client stream closed")
			return
		}
	}
	closeStream(p.target, "")
}

type relayPump struct {
	source  string
	target  string
	done    bool
	seenEnd bool
}

func (p *relayPump) run() {
	for {
		r, err := readHostStream(p.source)
		if err != nil {
			closeStream(p.target, "upstream stream failed")
			return
		}
		if len(r.Payload) > 0 {
			if bytes.Contains(r.Payload, []byte("[DONE]")) {
				p.seenEnd = true
			}
			if emitStreamChunk(p.target, r.Payload) != nil {
				closeStream(p.target, "client stream closed")
				return
			}
		}
		if r.Done {
			if !p.seenEnd {
				_ = emitStreamChunk(p.target, []byte("data: [DONE]\n\n"))
			}
			closeStream(p.target, "")
			return
		}
	}
}

// httpAllowlist reports whether an upstream path may be called through
// executor.http_request, matched case-insensitively by suffix against the
// adaptor's endpoints plus any configured path overrides.
func httpAllowlist(a Adaptor, c credential, path string) bool {
	matches := func(candidate string) bool {
		candidate = strings.ToLower(strings.TrimSpace(candidate))
		if i := strings.Index(candidate, "?"); i >= 0 {
			candidate = candidate[:i]
		}
		if candidate == "" {
			return false
		}
		return path == candidate || strings.HasSuffix(path, candidate)
	}
	path = strings.ToLower(strings.TrimSpace(path))
	for _, p := range a.HTTPEndpoints() {
		if matches(p) {
			return true
		}
	}
	for _, p := range overridePaths(c) {
		if matches(p) {
			return true
		}
	}
	return false
}

func httpRequest(req pluginapi.ExecutorHTTPRequest, sender httpSender) (pluginapi.ExecutorHTTPResponse, error) {
	c, err := readCredential(req.StorageJSON, req.Attributes)
	if err != nil {
		return pluginapi.ExecutorHTTPResponse{}, pluginabi.NewError("invalid_auth", "invalid OpenExtra credential", 401)
	}
	a, err := adaptorForCredential(c)
	if err != nil {
		return pluginapi.ExecutorHTTPResponse{}, err
	}
	upstreamPath := strings.TrimSpace(req.URL)
	if strings.Contains(upstreamPath, "://") {
		parsed, err := url.Parse(upstreamPath)
		if err != nil || parsed.Path == "" {
			return pluginapi.ExecutorHTTPResponse{}, pluginabi.NewError("invalid_request", "invalid executor HTTP URL", 400)
		}
		upstreamPath = parsed.Path
		if parsed.RawQuery != "" {
			upstreamPath += "?" + parsed.RawQuery
		}
	}
	pathOnly := upstreamPath
	if i := strings.Index(pathOnly, "?"); i >= 0 {
		pathOnly = pathOnly[:i]
	}
	if !httpAllowlist(a, c, pathOnly) {
		return pluginapi.ExecutorHTTPResponse{}, pluginabi.NewError("not_supported", "unsupported executor HTTP request", http.StatusNotImplemented)
	}
	if !strings.HasPrefix(upstreamPath, "/") {
		upstreamPath = "/" + upstreamPath
	}
	upstream := c.apiBase() + upstreamPath
	headers := http.Header{}
	for key, value := range a.Headers(c) {
		headers.Set(key, value)
	}
	for key, values := range req.Headers {
		canonical := http.CanonicalHeaderKey(key)
		switch canonical {
		case "Authorization", "Host", "Content-Length", "Api-Key":
			continue
		}
		headers[canonical] = append([]string(nil), values...)
	}
	if req.Body != nil && headers.Get("Content-Type") == "" {
		headers.Set("Content-Type", "application/json")
	}
	resp, err := sender.Do(pluginapi.HTTPRequest{Method: req.Method, URL: upstream, Headers: headers, Body: req.Body})
	if err != nil {
		return pluginapi.ExecutorHTTPResponse{}, pluginabi.NewError("transport_error", "upstream transport failed", 503)
	}
	return pluginapi.ExecutorHTTPResponse{StatusCode: resp.StatusCode, Headers: resp.Headers, Body: resp.Body}, nil
}
