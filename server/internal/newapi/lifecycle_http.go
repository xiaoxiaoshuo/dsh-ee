package newapi

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const lifecycleBudget = 20 * time.Second

// ErrRateLimited tells the job runner to defer the operation, never to retry
// a password or a write inline.
var ErrRateLimited = errors.New("New API 已限流，请稍后重试")

// A client is scoped to a single operation. Authentication is explicit per
// request so admin, login, and employee requests never share credentials.
type panelClient struct {
	root  string
	http  *http.Client
	admin panelAuth
}

type panelAuth struct {
	id    int64
	token string
	proof string
}

func (m *Manager) client(employeeID int64, marker string) (*panelClient, error) {
	if m == nil || m.AdminID <= 0 || !ValidAccessToken(m.AdminToken) {
		return nil, ErrManagerAuth
	}
	if err := ValidateBaseURL(m.BaseURL); err != nil {
		return nil, err
	}
	if employeeID <= 0 || !markerFormat.MatchString(marker) {
		return nil, ErrManagedIdentity
	}
	return &panelClient{
		root:  strings.TrimSuffix(strings.TrimSuffix(m.BaseURL, "/"), "/v1"),
		admin: panelAuth{id: m.AdminID, token: m.AdminToken},
		http: &http.Client{
			Transport:     &http.Transport{MaxResponseHeaderBytes: 64 << 10},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (c *panelClient) call(ctx context.Context, auth panelAuth, method, path string, input, output any, rejected error) error {
	var payload io.Reader
	if input != nil {
		raw, err := json.Marshal(input)
		if err != nil {
			return errResponse
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.root+path, payload)
	if err != nil {
		return errBase
	}
	req.Header.Set("Accept", "application/json")
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth.token != "" {
		req.Header.Set("Authorization", "Bearer "+auth.token)
		req.Header.Set("New-Api-User", strconv.FormatInt(auth.id, 10))
	}
	if auth.proof != "" {
		req.Header.Set("X-Security-Proof", auth.proof)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return errPanelRequest
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return ErrRateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return rejected
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse {
		return errResponse
	}
	var result struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	if json.Unmarshal(data, &result) != nil {
		return errResponse
	}
	if !result.Success {
		return rejected
	}
	if output != nil && (bytes.Equal(result.Data, []byte("null")) || json.Unmarshal(result.Data, output) != nil) {
		return errResponse
	}
	return nil
}

// rc.53 uses the same published login key for login and password step-up.
// Check both policy and key endpoint. Never fall back to plaintext on error.
func (c *panelClient) passwordFields(ctx context.Context, password string, wantEncryption bool) (map[string]any, error) {
	var info struct {
		Enabled *bool  `json:"enabled"`
		KID     string `json:"kid"`
		Key     string `json:"public_key"`
	}
	if err := c.call(ctx, panelAuth{}, http.MethodGet, "/api/user/login/encryption-key", nil, &info, errEncryption); err != nil {
		return nil, err
	}
	if info.Enabled == nil || *info.Enabled != wantEncryption {
		return nil, errEncryption
	}
	if !wantEncryption {
		return map[string]any{"password": password}, nil
	}
	block, _ := pem.Decode([]byte(info.Key))
	if block == nil || block.Type != "PUBLIC KEY" {
		return nil, errEncryption
	}
	digest := sha256.Sum256(block.Bytes)
	if info.KID != hex.EncodeToString(digest[:16]) {
		return nil, errEncryption
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	pub, ok := key.(*rsa.PublicKey)
	if err != nil || !ok || pub.N.BitLen() < 2048 || pub.N.BitLen() > 8192 {
		return nil, errEncryption
	}

	// Official v2 envelope (common/password_crypto.go), also supports long
	// Unicode admin passwords. The key ID is bound to the encrypted payload.
	secret := make([]byte, 32)
	if _, err = rand.Read(secret); err != nil {
		return nil, errEncryption
	}
	wrapped, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, secret, []byte("password-v2"))
	if err != nil {
		return nil, errEncryption
	}
	aesBlock, err := aes.NewCipher(secret)
	if err != nil {
		return nil, errEncryption
	}
	gcm, err := cipher.NewGCMWithRandomNonce(aesBlock)
	if err != nil {
		return nil, errEncryption
	}
	sealed := gcm.Seal(nil, nil, []byte(password), []byte("password-v2:"+info.KID))
	enc := base64.StdEncoding.EncodeToString
	envelope := "v2." + enc(wrapped) + "." + enc(sealed[:12]) + "." + enc(sealed[12:])
	return map[string]any{"password_encrypted": envelope, "encryption_key_id": info.KID}, nil
}

// New API caps page_size at 100. Never interpret an incomplete or inconsistent
// search result as permission to create a second account or token.
func panelPages[T any](ctx context.Context, c *panelClient, auth panelAuth, path string, rejected error, visit func(T) error) error {
	const pageSize = 100
	total := -1
	for page := 1; page <= 100; page++ {
		var data struct {
			Page  int  `json:"page"`
			Size  int  `json:"page_size"`
			Total *int `json:"total"`
			Items []T  `json:"items"`
		}
		uri := path + "p=" + strconv.Itoa(page) + "&page_size=100"
		if err := c.call(ctx, auth, http.MethodGet, uri, nil, &data, rejected); err != nil {
			return err
		}
		if data.Page != page || data.Size != pageSize || data.Total == nil || *data.Total < 0 || data.Items == nil || (total != -1 && total != *data.Total) {
			return errResponse
		}
		total = *data.Total
		if len(data.Items) != min(pageSize, total-(page-1)*pageSize) {
			return errResponse
		}
		for _, item := range data.Items {
			if err := visit(item); err != nil {
				return err
			}
		}
		if page*pageSize >= total {
			return nil
		}
	}
	return errResponse
}
