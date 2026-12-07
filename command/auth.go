package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func parseAuth(req pluginapi.AuthParseRequest) (pluginapi.AuthParseResponse, error) {
	var raw credential
	if err := json.Unmarshal(req.RawJSON, &raw); err != nil {
		if req.Provider == providerID {
			return pluginapi.AuthParseResponse{}, errors.New("Command Code auth record has invalid JSON")
		}
		return pluginapi.AuthParseResponse{Handled: false}, nil
	}
	if req.Provider != "" && req.Provider != providerID {
		return pluginapi.AuthParseResponse{Handled: false}, nil
	}
	metadata, err := decodeAuthMetadata(req.RawJSON)
	if err != nil {
		if req.Provider == providerID {
			return pluginapi.AuthParseResponse{}, errors.New("Command Code auth record has invalid JSON")
		}
		return pluginapi.AuthParseResponse{Handled: false}, nil
	}
	key := strings.TrimSpace(firstNonEmpty(raw.APIKey, stringField(metadata, "api-key")))
	claimable := raw.Type == providerID || raw.Type == "commandcode-go" || raw.Type == "cmdgo" || raw.Type == "command"
	if !claimable && req.Provider == providerID && key != "" {
		claimable = true
	}
	if !claimable {
		return pluginapi.AuthParseResponse{Handled: false}, nil
	}
	if key == "" || strings.ContainsAny(key, "\r\n\t ") {
		return pluginapi.AuthParseResponse{}, errors.New("Command Code auth record has no usable API key")
	}
	metadata["type"] = providerID
	metadata["api_key"] = key
	delete(metadata, "api-key")
	normalized, err := json.Marshal(metadata)
	if err != nil {
		return pluginapi.AuthParseResponse{}, errors.New("Command Code auth record could not be encoded")
	}
	return pluginapi.AuthParseResponse{Handled: true, Auth: pluginapi.AuthData{
		Provider:    providerID,
		ID:          authID(key),
		FileName:    req.FileName,
		Label:       firstNonEmpty(raw.Email, raw.UserName, raw.Label, raw.KeyName, "Command Code Go"),
		Prefix:      strings.Trim(strings.TrimSpace(stringField(metadata, "prefix")), "/"),
		ProxyURL:    strings.TrimSpace(firstNonEmpty(stringField(metadata, "proxy_url"), stringField(metadata, "proxy-url"))),
		Disabled:    boolField(metadata["disabled"]),
		StorageJSON: normalized,
		Metadata:    metadata,
		Attributes: map[string]string{
			"api_key":   key,
			"auth_kind": "oauth",
		},
	}}, nil
}

func refreshAuth(req pluginapi.AuthRefreshRequest) (pluginapi.AuthRefreshResponse, error) {
	c, err := readCredential(req.StorageJSON, req.Attributes)
	if err != nil {
		return pluginapi.AuthRefreshResponse{}, err
	}
	attrs := make(map[string]string, len(req.Attributes)+2)
	for k, v := range req.Attributes {
		attrs[k] = v
	}
	attrs["api_key"] = c.APIKey
	attrs["auth_kind"] = "oauth"
	return pluginapi.AuthRefreshResponse{Auth: pluginapi.AuthData{
		Provider:    req.AuthProvider,
		ID:          req.AuthID,
		Prefix:      strings.Trim(strings.TrimSpace(stringField(req.Metadata, "prefix")), "/"),
		ProxyURL:    strings.TrimSpace(firstNonEmpty(stringField(req.Metadata, "proxy_url"), stringField(req.Metadata, "proxy-url"))),
		Disabled:    boolField(req.Metadata["disabled"]),
		StorageJSON: req.StorageJSON,
		Metadata:    req.Metadata,
		Attributes:  attrs,
	}}, nil
}

func decodeAuthMetadata(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var metadata map[string]any
	if err := dec.Decode(&metadata); err != nil {
		return nil, err
	}
	if metadata == nil {
		metadata = map[string]any{}
	}
	return metadata, nil
}

func stringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return v
}

func boolField(v any) bool {
	switch value := v.(type) {
	case bool:
		return value
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(value))
		return err == nil && parsed
	default:
		return false
	}
}

// startLogin binds the CLI's loopback callback and returns the Studio page.
// The key arrives asynchronously in the POST /callback handler.
func startLogin(req pluginapi.AuthLoginStartRequest) (pluginapi.AuthLoginStartResponse, error) {
	state, err := randomToken(32)
	if err != nil {
		return pluginapi.AuthLoginStartResponse{}, errors.New("cannot create sign-in state")
	}
	session, err := bindLoginListener(state)
	if err != nil {
		return pluginapi.AuthLoginStartResponse{}, err
	}
	signInURL := getConfig().StudioBase + "/studio/auth/cli?callback=" +
		urlQueryEscape(session.callbackURL) + "&state=" + urlQueryEscape(state)
	session.signInURL = signInURL
	return pluginapi.AuthLoginStartResponse{
		Provider:  providerID,
		URL:       signInURL,
		State:     state,
		ExpiresAt: session.expires,
		Metadata:  map[string]any{"callback_url": session.callbackURL},
	}, nil
}

func pollLogin(req pluginapi.AuthLoginPollRequest) pluginapi.AuthLoginPollResponse {
	session, ok := snapshotLogin(req.State)
	if !ok {
		return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusError, Message: "sign-in session not found"}
	}
	if time.Now().After(session.expires) {
		stopLogin(req.State)
		return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusError, Message: "sign-in expired"}
	}
	if session.err != "" {
		stopLogin(req.State)
		return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusError, Message: session.err}
	}
	if session.apiKey == "" {
		return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusPending, Message: "waiting for the browser callback"}
	}
	key := session.apiKey
	userID, userName, keyName := session.userID, session.userName, session.keyName
	stopLogin(req.State)
	storage, _ := json.Marshal(credential{
		Type: providerID, APIKey: key, Label: firstNonEmpty(userName, "Command Code Go"),
		UserID: userID, UserName: userName, KeyName: keyName,
	})
	return pluginapi.AuthLoginPollResponse{
		Status: pluginapi.AuthLoginStatusSuccess,
		Auth: pluginapi.AuthData{
			Provider: providerID, ID: authID(key), FileName: "command-" + authID(key)[:12] + ".json",
			Label: firstNonEmpty(userName, "Command Code Go"), StorageJSON: storage,
			Metadata: map[string]any{"type": providerID, "api_key": key, "user_name": userName, "key_name": keyName},
			Attributes: map[string]string{
				"api_key":   key,
				"auth_kind": "oauth",
			},
		},
	}
}

func authID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:8])
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
