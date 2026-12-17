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

// NewClientFromEnv builds the client from ASC_KEY_ID, ASC_ISSUER_ID and
// ASC_KEY_FILE (same names as Trove's testflight.py). Values are never printed.
// Credentials can be exported from a Trove database to a private temp file.
func NewClientFromEnv() (*APIClient, error) {
	keyID := os.Getenv("ASC_KEY_ID")
	issuerID := os.Getenv("ASC_ISSUER_ID")
	keyFile := os.Getenv("ASC_KEY_FILE")
	if keyID == "" {
		return nil, fmt.Errorf("ASC_KEY_ID is not set")
	}
	if issuerID == "" {
		return nil, fmt.Errorf("ASC_ISSUER_ID is not set")
	}
	if keyFile == "" {
		return nil, fmt.Errorf("ASC_KEY_FILE is not set")
	}
	info, err := os.Stat(keyFile)
	if err != nil || info.IsDir() {
		return nil, fmt.Errorf("ASC_KEY_FILE does not point to a readable file")
	}
	return &APIClient{
		KeyID: keyID, IssuerID: issuerID, KeyFile: keyFile,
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
