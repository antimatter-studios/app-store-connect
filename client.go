package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const apiBase = "https://api.appstoreconnect.apple.com/"

// Client is the small App Store Connect surface the planner needs. Tests use a
// fake implementation; APIClient is the real implementation.
type Client interface {
	Do(method, path string, body any) (map[string]any, error)
}

type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.Status, e.Message)
}

func isNotFound(err error) bool {
	apiErr, ok := err.(*APIError)
	return ok && apiErr.Status == http.StatusNotFound
}

type APIClient struct {
	KeyID    string
	IssuerID string
	KeyFile  string
	HTTP     *http.Client
	Sleep    func(time.Duration)
}

// NewClient builds the client from resolved credentials. Values are never
// printed. Credentials may come from Trove or the flat ASC_* environment.
func NewClient(credentials *Credentials) (*APIClient, error) {
	if credentials == nil || credentials.KeyID == "" || credentials.IssuerID == "" || credentials.KeyFile == "" {
		return nil, fmt.Errorf("App Store Connect credentials are incomplete")
	}
	info, err := os.Stat(credentials.KeyFile)
	if err != nil || info.IsDir() {
		return nil, fmt.Errorf("App Store Connect key file is not readable")
	}
	return &APIClient{
		KeyID: credentials.KeyID, IssuerID: credentials.IssuerID, KeyFile: credentials.KeyFile,
		HTTP:  &http.Client{Timeout: 60 * time.Second},
		Sleep: time.Sleep,
	}, nil
}

func (c *APIClient) token() (string, error) {
	raw, err := os.ReadFile(c.KeyFile)
	if err != nil {
		return "", fmt.Errorf("cannot read ASC_KEY_FILE")
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return "", fmt.Errorf("ASC_KEY_FILE is not a PEM key")
	}
	var key *ecdsa.PrivateKey
	if parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		if ecKey, ok := parsed.(*ecdsa.PrivateKey); ok {
			key = ecKey
		}
	}
	if key == nil {
		if ecKey, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
			key = ecKey
		}
	}
	if key == nil {
		return "", fmt.Errorf("ASC_KEY_FILE is not an EC private key")
	}
	now := time.Now().Unix()
	header, _ := json.Marshal(map[string]any{"alg": "ES256", "kid": c.KeyID, "typ": "JWT"})
	payload, _ := json.Marshal(map[string]any{
		"iss": c.IssuerID, "iat": now, "exp": now + 1200, "aud": "appstoreconnect-v1",
	})
	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(header) + "." + enc.EncodeToString(payload)
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", fmt.Errorf("could not sign App Store Connect API token")
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signingInput + "." + enc.EncodeToString(sig), nil
}

// Upload sends raw bytes to a pre-signed upload URL returned in uploadOperations.
func (c *APIClient) Upload(method, uploadURL string, headers map[string]string, body []byte) error {
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 120 * time.Second}
	}
	req, err := http.NewRequest(method, uploadURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("upload: network error")
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := strings.TrimSpace(string(raw))
		if len(detail) > 400 {
			detail = detail[:400]
		}
		return &APIError{Status: resp.StatusCode, Message: detail}
	}
	return nil
}

func (c *APIClient) Do(method, path string, body any) (map[string]any, error) {
	url := path
	if !strings.HasPrefix(path, "http") {
		url = apiBase + path
	}
	var payload []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = encoded
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	sleep := c.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	for attempt := 0; attempt < 4; attempt++ {
		token, err := c.token()
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequest(method, url, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("%s %s: network error", method, strings.Split(path, "?")[0])
		}
		raw, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("%s %s: could not read response", method, strings.Split(path, "?")[0])
		}
		if resp.StatusCode < 300 {
			if len(raw) == 0 {
				return map[string]any{}, nil
			}
			var result map[string]any
			if err := json.Unmarshal(raw, &result); err != nil {
				return nil, fmt.Errorf("%s %s: invalid JSON response", method, strings.Split(path, "?")[0])
			}
			return result, nil
		}
		detail := strings.TrimSpace(string(raw))
		var parsed map[string]any
		if json.Unmarshal(raw, &parsed) == nil {
			if errors, ok := parsed["errors"]; ok {
				if encoded, err := json.Marshal(errors); err == nil {
					detail = string(encoded)
				}
			}
		}
		if len(detail) > 800 {
			detail = detail[:800]
		}
		status := resp.StatusCode
		if status >= 500 && attempt < 3 {
			sleep(time.Duration(attempt+1) * 2 * time.Second)
			continue
		}
		return nil, &APIError{Status: status, Message: detail}
	}
	return nil, fmt.Errorf("%s %s failed", method, strings.Split(path, "?")[0])
}
