package env

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/integration/external/oauth"
)

const vertexRoot = "https://aiplatform.googleapis.com/v1"

var vertexSegment = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func vertexKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "gcp-vertex-credentials" || strings.HasPrefix(key, "<") && strings.HasSuffix(key, ">") {
		return ""
	}
	return key
}

func (r Registry) vertexTransport(endpoint *Endpoint) error {
	endpoint.Key = vertexKey(endpoint.Key)
	if endpoint.Key != "" {
		return nil
	}
	env := r.keys["google-vertex"].Env
	value := func(name string) string {
		if v := env[name]; v != "" {
			return v
		}
		return os.Getenv(name)
	}
	project := value("GOOGLE_CLOUD_PROJECT")
	if project == "" {
		project = value("GCLOUD_PROJECT")
	}
	location := value("GOOGLE_CLOUD_LOCATION")
	if !vertexSegment.MatchString(project) || !vertexSegment.MatchString(location) {
		return errors.New("set GOOGLE_CLOUD_API_KEY or configure Google Cloud credentials, project and location")
	}
	path := value("GOOGLE_APPLICATION_CREDENTIALS")
	if path == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		path = filepath.Join(dir, "gcloud", "application_default_credentials.json")
		if _, err := os.Stat(path); os.IsNotExist(err) {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			path = filepath.Join(home, ".config", "gcloud", "application_default_credentials.json")
		}
	}
	if !filepath.IsAbs(path) {
		return errors.New("GOOGLE_APPLICATION_CREDENTIALS must name an absolute file")
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a Google credentials file")
	}
	host := "aiplatform.googleapis.com"
	if location != "global" {
		host = location + "-" + host
	}
	endpoint.URL = "https://" + host + "/v1/projects/" + project + "/locations/" + location
	endpoint.Token = oauth.VertexToken(path)
	return nil
}
