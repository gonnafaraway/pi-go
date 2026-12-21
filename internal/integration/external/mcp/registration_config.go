package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var serverName = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func ValidateRegistration(name string, raw json.RawMessage) error {
	if !serverName.MatchString(name) {
		return fmt.Errorf("invalid MCP server name %q", name)
	}
	var fields struct {
		config
		Type string
		Auth json.RawMessage
	}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return fmt.Errorf("invalid configuration for MCP server %q", name)
	}
	var props map[string]json.RawMessage
	if err := json.Unmarshal(raw, &props); err != nil {
		return err
	}
	for _, key := range []string{
		"enabled", "timeout", "description", "protocol", "command", "args", "env", "cwd",
		"url", "headers", "oauth", "exposure", "toolExposure", "type",
	} {
		if string(props[key]) == "null" {
			return fmt.Errorf("invalid MCP field %q", key)
		}
	}
	spec := fields.config
	if (spec.URL == "") == (spec.Command == "") {
		return errors.New("MCP server requires either a command or URL")
	}
	if !validExposure(spec.Exposure) || props["exposure"] != nil && spec.Exposure == "" {
		return errors.New("invalid MCP exposure")
	}
	if props["timeout"] != nil && spec.Timeout <= 0 || spec.Timeout > 86400 {
		return errors.New("invalid MCP timeout")
	}
	if props["protocol"] != nil && spec.Protocol != "auto" && spec.Protocol != statelessVersion {
		return errors.New("unsupported MCP protocol")
	}
	if len(fields.Auth) != 0 {
		return errors.New("provider credentials are unavailable to registered MCP servers")
	}
	if spec.URL != "" {
		if fields.Type != "" && fields.Type != "http" && fields.Type != "streamable-http" {
			return errors.New("invalid MCP HTTP transport")
		}
		u, err := url.Parse(spec.URL)
		if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return errors.New("invalid MCP HTTP URL")
		}
		return spec.OAuth.validate(props["oauth"])
	}
	if fields.Type != "" && fields.Type != "stdio" {
		return errors.New("invalid MCP stdio transport")
	}
	return nil
}

func (s oauthSettings) validate(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for key, value := range fields {
		if string(value) == "null" {
			return fmt.Errorf("invalid MCP OAuth field %q", key)
		}
	}
	if fields["callbackPort"] != nil && (s.CallbackPort < 1 || s.CallbackPort > 65535) {
		return errors.New("invalid MCP OAuth callback port")
	}
	if fields["callbackUrl"] != nil && s.CallbackURL == "" {
		return errors.New("empty MCP OAuth callback URL")
	}
	if fields["clientName"] != nil && strings.TrimSpace(s.ClientName) == "" {
		return errors.New("empty MCP OAuth client name")
	}
	callback, err := s.callbackURL()
	if err != nil {
		return err
	}
	if fields["clientRegistration"] != nil {
		switch s.ClientRegistration {
		case "auto", "dcr":
		case "cimd":
			if fields["clientId"] != nil || fields["clientName"] != nil || callback.Path != "/callback" ||
				callback.Hostname() == "::1" {
				return errors.New("MCP client metadata document conflicts with OAuth settings")
			}
		default:
			return errors.New("invalid MCP OAuth client registration")
		}
	}
	if fields["authServerMetadataUrl"] != nil {
		_, err = oauthURL(s.AuthServerMetadataURL)
	}
	return err
}
