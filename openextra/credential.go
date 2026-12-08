package main

import (
	"encoding/json"
	"errors"
	"strings"
)

// credential is the persisted auth record for one OpenAI-compatible account.
// base_url lets each account point at a different upstream (OpenAI, Azure
// OpenAI, OpenRouter, Ollama, vLLM, ...); api_type selects the API family
// the account speaks.
type credential struct {
	Type         string            `json:"type"`
	APIKey       string            `json:"api_key"`
	APIType      string            `json:"api_type,omitempty"`
	BaseURL      string            `json:"base_url,omitempty"`
	Organization string            `json:"organization,omitempty"`
	Project      string            `json:"project,omitempty"`
	Label        string            `json:"label,omitempty"`
	Endpoints    map[string]string `json:"endpoints,omitempty"`
}

func readCredential(storage []byte, attributes map[string]string) (credential, error) {
	var c credential
	if len(storage) > 0 {
		if err := json.Unmarshal(storage, &c); err != nil {
			return c, errors.New("invalid OpenExtra credential")
		}
	}
	c.APIKey = strings.TrimSpace(c.APIKey)
	if c.APIKey == "" && attributes != nil {
		c.APIKey = strings.TrimSpace(attributes["api_key"])
	}
	if c.APIKey == "" {
		return c, errors.New("OpenExtra credential has no API key")
	}
	if strings.ContainsAny(c.APIKey, "\r\n\t ") {
		return c, errors.New("OpenExtra API key contains whitespace")
	}
	if strings.TrimSpace(c.BaseURL) == "" {
		if attributes != nil {
			c.BaseURL = strings.TrimSpace(attributes["base_url"])
		}
		if strings.TrimSpace(c.BaseURL) == "" {
			c.BaseURL = getConfig().APIBase
		}
	}
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if c.BaseURL == "" || (!strings.HasPrefix(c.BaseURL, "https://") && !strings.HasPrefix(c.BaseURL, "http://")) {
		return c, errors.New("OpenExtra credential has an invalid base_url")
	}
	c.APIType = strings.ToLower(strings.TrimSpace(c.APIType))
	if c.APIType == "" {
		if attributes != nil {
			c.APIType = strings.ToLower(attributesValue(attributes, "api_type"))
		}
		if c.APIType == "" {
			c.APIType = getConfig().APIType
		}
	}
	if _, err := adaptorFor(c.APIType); err != nil {
		return c, err
	}
	c.Organization = firstNonEmpty(c.Organization, attributesValue(attributes, "organization"), getConfig().Organization)
	c.Project = firstNonEmpty(c.Project, attributesValue(attributes, "project"), getConfig().Project)
	return c, nil
}

func attributesValue(attributes map[string]string, key string) string {
	if attributes == nil {
		return ""
	}
	return strings.TrimSpace(attributes[key])
}

// apiBase is the OpenAI-compatible origin this account talks to.
func (c credential) apiBase() string {
	if strings.TrimSpace(c.BaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	}
	return getConfig().APIBase
}

func (c credential) label() string {
	return firstNonEmpty(c.Label, "OpenAI-compatible")
}
