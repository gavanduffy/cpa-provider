package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
)

// imageIsEdits reports whether a CPA image payload targets the edits
// endpoint. Edits uploads carry an "image" member (JSON branch) or arrive as
// multipart bodies, which are never valid JSON; plain generations are always
// JSON without "image".
func imageIsEdits(payload []byte) bool {
	if !json.Valid(payload) {
		return true
	}
	var doc struct {
		Image json.RawMessage `json:"image"`
	}
	if err := json.Unmarshal(payload, &doc); err != nil {
		return false
	}
	trimmed := bytes.TrimSpace(doc.Image)
	return len(trimmed) > 0 && string(trimmed) != "null"
}

// setModelField restamps the model member of a JSON payload.
func setModelField(payload []byte, model string) ([]byte, error) {
	var doc map[string]any
	if err := json.Unmarshal(payload, &doc); err != nil {
		return nil, pluginabi.NewError("invalid_request", "invalid request payload", 400)
	}
	doc["model"] = model
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, pluginabi.NewError("invalid_request", "cannot encode request payload", 400)
	}
	return raw, nil
}

// restampMultipartModel rewrites the model field of a multipart body (image
// edits, transcriptions) while passing every other part through untouched.
// extraFields are merged into the form (used for e.g. stream=true).
func restampMultipartModel(payload []byte, model string, contentType string, extraFields map[string]string) ([]byte, string, error) {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(mediaType)), "multipart/") {
		return payload, contentType, nil
	}
	boundary := strings.TrimSpace(params["boundary"])
	if boundary == "" {
		return nil, "", pluginabi.NewError("invalid_request", "multipart boundary is missing", 400)
	}
	reader := multipart.NewReader(bytes.NewReader(payload), boundary)
	form, err := reader.ReadForm(32 << 20)
	if err != nil {
		return nil, "", pluginabi.NewError("invalid_request", "cannot read multipart request", 400)
	}
	defer func() { _ = form.RemoveAll() }()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("model", model); err != nil {
		return nil, "", pluginabi.NewError("invalid_request", "cannot encode request", 400)
	}
	for key, value := range extraFields {
		if err := writer.WriteField(key, value); err != nil {
			return nil, "", pluginabi.NewError("invalid_request", "cannot encode request", 400)
		}
	}
	for key, values := range form.Value {
		if key == "model" {
			continue
		}
		if _, dup := extraFields[key]; dup {
			continue
		}
		for _, value := range values {
			if err := writer.WriteField(key, value); err != nil {
				return nil, "", pluginabi.NewError("invalid_request", "cannot encode request", 400)
			}
		}
	}
	for key, files := range form.File {
		for _, fileHeader := range files {
			if fileHeader == nil {
				continue
			}
			src, err := fileHeader.Open()
			if err != nil {
				return nil, "", pluginabi.NewError("invalid_request", "cannot read multipart request", 400)
			}
			header := make(textproto.MIMEHeader)
			for k, v := range fileHeader.Header {
				header[k] = append([]string(nil), v...)
			}
			header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, key, fileHeader.Filename))
			if header.Get("Content-Type") == "" {
				header.Set("Content-Type", "application/octet-stream")
			}
			part, err := writer.CreatePart(header)
			if err != nil {
				_ = src.Close()
				return nil, "", pluginabi.NewError("invalid_request", "cannot encode request", 400)
			}
			if _, err := io.Copy(part, src); err != nil {
				_ = src.Close()
				return nil, "", pluginabi.NewError("invalid_request", "cannot encode request", 400)
			}
			_ = src.Close()
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", pluginabi.NewError("invalid_request", "cannot encode request", 400)
	}
	return body.Bytes(), writer.FormDataContentType(), nil
}

func stripModelPrefix(model string) string {
	model = strings.TrimSpace(model)
	if i := strings.LastIndex(model, "/"); i >= 0 {
		return strings.TrimSpace(model[i+1:])
	}
	return model
}

// wrapJSONSSE frames a complete non-streaming JSON document as a single SSE
// data event followed by [DONE]. It lets stream:true callers work against
// upstreams that ignore the stream flag and answer with plain JSON.
func wrapJSONSSE(body []byte) []byte {
	out := append([]byte("data: "), bytes.TrimSpace(body)...)
	out = append(out, '\n', '\n')
	return append(out, []byte("data: [DONE]\n\n")...)
}

// upstreamError maps an OpenAI-compatible refusal onto the status and code
// CPA's routing and cooldown pipeline reads.
func upstreamError(status int, body []byte) error {
	if status == 0 {
		status = http.StatusBadGateway
	}
	message := upstreamMessage(body)
	switch {
	case status == http.StatusUnauthorized:
		return pluginabi.NewError("invalid_auth", "upstream rejected the API key", 401)
	case status == http.StatusForbidden:
		return pluginabi.NewError("forbidden", firstNonEmpty(message, "upstream refused the request"), 403)
	case status == http.StatusTooManyRequests:
		return pluginabi.NewError("rate_limit", firstNonEmpty(message, "upstream rate limit reached"), 429)
	case status == http.StatusNotFound:
		return pluginabi.NewError("unknown_model", firstNonEmpty(message, "upstream model not found"), 400)
	case status == http.StatusRequestEntityTooLarge:
		return pluginabi.NewError("invalid_request", firstNonEmpty(message, "upstream request is too large"), 413)
	case status >= 400 && status < 500:
		return pluginabi.NewError("invalid_request", firstNonEmpty(message, fmt.Sprintf("upstream rejected the request with HTTP %d", status)), status)
	default:
		return pluginabi.NewError("upstream_error", firstNonEmpty(message, fmt.Sprintf("upstream error HTTP %d", status)), 502)
	}
}

func upstreamMessage(body []byte) string {
	var doc struct {
		Message string `json:"message"`
		Detail  any    `json:"detail"`
		ErrMsg  string `json:"err_msg"`
		Error   struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return ""
	}
	detailStr := ""
	switch v := doc.Detail.(type) {
	case string:
		detailStr = v
	case map[string]any:
		if m, ok := v["message"].(string); ok {
			detailStr = m
		}
	}
	return firstNonEmpty(doc.Error.Message, doc.Error.Code, doc.Message, doc.ErrMsg, detailStr)
}

type parsedAudioUpload struct {
	Filename    string
	ContentType string
	Data        []byte
	Fields      map[string]string
}

// extractMultipartAudio reads the first uploaded audio file (under "file" or
// "audio") and all text fields from an inbound multipart/form-data upload.
func extractMultipartAudio(payload []byte, contentType string) (parsedAudioUpload, error) {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(mediaType)), "multipart/") {
		return parsedAudioUpload{}, pluginabi.NewError("invalid_request", "multipart audio upload is required", 400)
	}
	boundary := strings.TrimSpace(params["boundary"])
	if boundary == "" {
		return parsedAudioUpload{}, pluginabi.NewError("invalid_request", "multipart boundary is missing", 400)
	}
	reader := multipart.NewReader(bytes.NewReader(payload), boundary)
	form, err := reader.ReadForm(32 << 20)
	if err != nil {
		return parsedAudioUpload{}, pluginabi.NewError("invalid_request", "cannot read multipart upload", 400)
	}
	defer func() { _ = form.RemoveAll() }()

	fields := make(map[string]string, len(form.Value))
	for k, vals := range form.Value {
		if len(vals) > 0 {
			fields[k] = strings.TrimSpace(vals[0])
		}
	}
	var fh *multipart.FileHeader
	for _, key := range []string{"file", "audio"} {
		if list := form.File[key]; len(list) > 0 && list[0] != nil {
			fh = list[0]
			break
		}
	}
	if fh == nil {
		for _, list := range form.File {
			if len(list) > 0 && list[0] != nil {
				fh = list[0]
				break
			}
		}
	}
	if fh == nil {
		return parsedAudioUpload{}, pluginabi.NewError("invalid_request", "audio file part is required", 400)
	}
	src, err := fh.Open()
	if err != nil {
		return parsedAudioUpload{}, pluginabi.NewError("invalid_request", "cannot open uploaded audio file", 400)
	}
	defer func() { _ = src.Close() }()
	data, err := io.ReadAll(io.LimitReader(src, maxManagementMediaBytes+1))
	if err != nil || len(data) == 0 {
		return parsedAudioUpload{}, pluginabi.NewError("invalid_request", "uploaded audio file is empty", 400)
	}
	if len(data) > maxManagementMediaBytes {
		return parsedAudioUpload{}, pluginabi.NewError("invalid_request", "uploaded audio file is too large", 413)
	}
	ct := strings.TrimSpace(fh.Header.Get("Content-Type"))
	if ct == "" {
		ct = inferAudioContentType(fh.Filename)
	}
	return parsedAudioUpload{
		Filename:    firstNonEmpty(fh.Filename, "audio.mp3"),
		ContentType: ct,
		Data:        data,
		Fields:      fields,
	}, nil
}

// buildMultipartAudio encodes an audio buffer and text fields into a fresh
// multipart/form-data body using the provider's expected file field name.
func buildMultipartAudio(fileField string, upload parsedAudioUpload, fields map[string]string) ([]byte, string, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for k, v := range fields {
		if strings.TrimSpace(v) == "" {
			continue
		}
		if err := writer.WriteField(k, v); err != nil {
			return nil, "", pluginabi.NewError("invalid_request", "cannot encode multipart fields", 400)
		}
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, fileField, upload.Filename))
	header.Set("Content-Type", firstNonEmpty(upload.ContentType, "application/octet-stream"))
	part, err := writer.CreatePart(header)
	if err != nil {
		return nil, "", pluginabi.NewError("invalid_request", "cannot create multipart file part", 400)
	}
	if _, err := part.Write(upload.Data); err != nil {
		return nil, "", pluginabi.NewError("invalid_request", "cannot write multipart audio data", 400)
	}
	if err := writer.Close(); err != nil {
		return nil, "", pluginabi.NewError("invalid_request", "cannot close multipart body", 400)
	}
	return buf.Bytes(), writer.FormDataContentType(), nil
}

func inferAudioContentType(filename string) string {
	lower := strings.ToLower(strings.TrimSpace(filename))
	switch {
	case strings.HasSuffix(lower, ".wav"):
		return "audio/wav"
	case strings.HasSuffix(lower, ".ogg"), strings.HasSuffix(lower, ".opus"):
		return "audio/ogg"
	case strings.HasSuffix(lower, ".flac"):
		return "audio/flac"
	case strings.HasSuffix(lower, ".m4a"):
		return "audio/mp4"
	case strings.HasSuffix(lower, ".webm"):
		return "audio/webm"
	case strings.HasSuffix(lower, ".mp4"):
		return "video/mp4"
	default:
		return "audio/mpeg"
	}
}
