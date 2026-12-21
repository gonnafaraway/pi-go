// Package azure resolves Azure OpenAI endpoints and deployment aliases.
package azure

import (
	"errors"
	"net/url"
	"os"
	"regexp"
	"strings"
)

const Responses = "azure-openai-responses"

type Options struct {
	APIVersion     string
	DeploymentName string
}

var resourceName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

func BaseURL(explicit string) (string, error) {
	base := strings.TrimSpace(explicit)
	if base == "" {
		base = strings.TrimSpace(os.Getenv("AZURE_OPENAI_BASE_URL"))
	}
	if base == "" {
		resource := strings.TrimSpace(os.Getenv("AZURE_OPENAI_RESOURCE_NAME"))
		if resource == "" {
			return "", errors.New("set AZURE_OPENAI_BASE_URL or AZURE_OPENAI_RESOURCE_NAME")
		}
		if !resourceName.MatchString(resource) {
			return "", errors.New("invalid Azure resource name")
		}
		base = "https://" + resource + ".openai.azure.com"
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" ||
		u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("invalid Azure OpenAI URL")
	}
	host := strings.ToLower(u.Hostname())
	u.Path = strings.TrimRight(u.Path, "/")
	if strings.HasSuffix(host, ".openai.azure.com") || strings.HasSuffix(host, ".cognitiveservices.azure.com") ||
		strings.HasSuffix(host, ".ai.azure.com") {
		switch u.Path {
		case "", "/openai", "/openai/v1/responses":
			u.Path = "/openai/v1"
			u.RawQuery = ""
		}
	}
	if u.RawQuery != "" || u.ForceQuery {
		return "", errors.New("use AZURE_OPENAI_API_VERSION instead of a base URL query")
	}
	return u.String(), nil
}

func (o Options) Deployment(model string) string {
	if o.DeploymentName != "" {
		return o.DeploymentName
	}
	name := model
	for entry := range strings.SplitSeq(os.Getenv("AZURE_OPENAI_DEPLOYMENT_NAME_MAP"), ",") {
		id, value, ok := strings.Cut(entry, "=")
		if ok && strings.TrimSpace(id) == model && strings.TrimSpace(value) != "" {
			name = strings.TrimSpace(value)
		}
	}
	return name
}

func (o Options) ResponsesPath() string {
	version := o.APIVersion
	if version == "" {
		version = os.Getenv("AZURE_OPENAI_API_VERSION")
	}
	if version == "" {
		version = "v1"
	}
	return "/responses?api-version=" + url.QueryEscape(version)
}
