// Package bedrock implements ConverseStream protocol support for Pi.
package bedrock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/config"
)

const API = "bedrock-converse-stream"

type Options struct {
	Profile            string
	UseCredentialChain bool
	CacheRetention     string
	MaxTokens          int
	Temperature        *float64
	ToolChoice         string
	RequestMetadata    map[string]string
}

var (
	arnRegion   = regexp.MustCompile(`^arn:aws(?:-[a-z0-9-]+)?:bedrock:([a-z0-9-]+):`)
	regionName  = regexp.MustCompile(`^[a-z]{2}(?:-[a-z0-9]+)+-[0-9]+$`)
	runtimeHost = regexp.MustCompile(`^bedrock-runtime\.([a-z0-9-]+)\.amazonaws\.com(?:\.cn)?$`)
)

func Available(profile string) bool {
	if profile != "" || os.Getenv("AWS_PROFILE") != "" {
		return true
	}
	if os.Getenv("AWS_ACCESS_KEY_ID") != "" && os.Getenv("AWS_SECRET_ACCESS_KEY") != "" {
		return true
	}
	for _, key := range []string{"AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_CONTAINER_CREDENTIALS_FULL_URI", "AWS_WEB_IDENTITY_TOKEN_FILE"} {
		if os.Getenv(key) != "" {
			return true
		}
	}
	return false
}

// Endpoint keeps the region embedded in an inference-profile ARN authoritative.
func Endpoint(model, profile, fallback string) (string, error) {
	region := os.Getenv("AWS_REGION")
	if region == "" {
		region = os.Getenv("AWS_DEFAULT_REGION")
	}
	if match := arnRegion.FindStringSubmatch(model); len(match) > 1 {
		region = match[1]
	}
	if profile == "" {
		profile = os.Getenv("AWS_PROFILE")
	}
	if region == "" && profile != "" {
		if cfg, err := config.LoadSharedConfigProfile(context.Background(), profile); err == nil {
			region = cfg.Region
		}
	}
	if region == "" && fallback != "" {
		return fallback, nil
	}
	if region == "" {
		region = "us-east-1"
	}
	if !regionName.MatchString(region) {
		return "", errors.New("invalid Bedrock region")
	}
	suffix := ".amazonaws.com"
	if strings.HasPrefix(region, "cn-") {
		suffix += ".cn"
	}
	return "https://bedrock-runtime." + region + suffix, nil
}

// Sign is called only for AWS credential-chain requests. Custom endpoints
// require explicitly supplied authentication and never receive IAM signatures.
func Sign(req *http.Request, data []byte, profile string) error {
	match := runtimeHost.FindStringSubmatch(req.URL.Host)
	if len(match) != 2 || req.URL.Scheme != "https" || req.URL.User != nil || !regionName.MatchString(match[1]) {
		return errors.New("AWS credentials require a standard Bedrock runtime endpoint")
	}
	region := match[1]
	opts := []func(*config.LoadOptions) error{config.WithRegion(region)}
	if profile != "" {
		opts = append(opts, config.WithSharedConfigProfile(profile))
	}
	cfg, err := config.LoadDefaultConfig(req.Context(), opts...)
	if err != nil {
		return err
	}
	credentials, err := cfg.Credentials.Retrieve(req.Context())
	if err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	return v4.NewSigner().
		SignHTTP(req.Context(), credentials, req, hex.EncodeToString(digest[:]), "bedrock", region, time.Now())
}
