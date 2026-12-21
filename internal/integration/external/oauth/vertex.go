package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"
)

const googleTokenURL = "https://oauth2.googleapis.com/token"

// VertexToken reads local Google credentials only when the model actually runs.
// The user profile is trusted to select a file, never a token exchange host.
func VertexToken(path string) func(context.Context) (string, error) {
	var mu sync.Mutex
	var cached *oauth2.Token
	return func(ctx context.Context) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if cached.Valid() {
			return cached.AccessToken, nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		client := http.Client{Timeout: 30 * time.Second}
		if custom, ok := ctx.Value(oauth2.HTTPClient).(*http.Client); ok && custom != nil {
			client = *custom
		}
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		ctx = context.WithValue(ctx, oauth2.HTTPClient, &client)
		cached, err = exchangeGoogle(ctx, data)
		if err != nil {
			return "", err
		}
		return cached.AccessToken, nil
	}
}

func exchangeGoogle(ctx context.Context, data []byte) (*oauth2.Token, error) {
	var c struct {
		Type       string `json:"type"`
		ClientID   string `json:"client_id"`
		Secret     string `json:"client_secret"`
		Refresh    string `json:"refresh_token"`
		Email      string `json:"client_email"`
		PrivateKey string `json:"private_key"`
		KeyID      string `json:"private_key_id"`
		TokenURI   string `json:"token_uri"`
	}
	if json.Unmarshal(data, &c) != nil {
		return nil, errors.New("invalid Google Cloud credentials file")
	}
	if c.TokenURI != "" && c.TokenURI != googleTokenURL {
		return nil, errors.New("unsupported Google token endpoint")
	}
	switch c.Type {
	case "authorized_user":
		if c.ClientID == "" || c.Secret == "" || c.Refresh == "" {
			return nil, errors.New("incomplete Google user credentials")
		}
		config := oauth2.Config{
			ClientID: c.ClientID, ClientSecret: c.Secret,
			Endpoint: oauth2.Endpoint{TokenURL: googleTokenURL, AuthStyle: oauth2.AuthStyleInParams},
		}
		return config.TokenSource(ctx, &oauth2.Token{RefreshToken: c.Refresh}).Token()
	case "service_account":
		if c.Email == "" || c.PrivateKey == "" {
			return nil, errors.New("incomplete Google service account credentials")
		}
		config := jwt.Config{
			Email: c.Email, PrivateKey: []byte(c.PrivateKey), PrivateKeyID: c.KeyID,
			TokenURL: googleTokenURL, Scopes: []string{"https://www.googleapis.com/auth/cloud-platform"},
		}
		return config.TokenSource(ctx).Token()
	default:
		return nil, errors.New("expected authorized_user or service_account Google credentials")
	}
}
