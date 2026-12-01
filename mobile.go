package weread

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

const defaultMobileAPI = "https://i.weread.qq.com"

// MobileClient implements the E-Ink/mobile WeRead API used for notes and
// reviews. It has no Node.js or weread-omni dependency.
type MobileClient struct {
	BaseURL         string
	HTTPClient      *http.Client
	Credentials     Credentials
	CredentialsPath string

	mu    sync.Mutex
	token string
}

// NewMobileClient creates a client. AccessToken may be empty; it is minted
// from RefreshToken on first use.
func NewMobileClient(c Credentials) (*MobileClient, error) {
	if c.VID == "" || c.RefreshToken == "" || c.DeviceID == "" {
		return nil, fmt.Errorf("incomplete WeRead credentials")
	}
	return &MobileClient{
		BaseURL:     defaultMobileAPI,
		HTTPClient:  &http.Client{Timeout: 45_000_000_000},
		Credentials: c,
		token:       c.AccessToken,
	}, nil
}

func (c *MobileClient) endpoint(path string) string {
	base := c.BaseURL
	if base == "" {
		base = defaultMobileAPI
	}
	return strings.TrimRight(base, "/") + path
}

func (c *MobileClient) client() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}

// Refresh forces a new access token from the stored refresh token and saves
// rotated credentials when CredentialsPath is set.
func (c *MobileClient) Refresh(ctx context.Context) (Credentials, error) {
	if _, err := c.accessToken(ctx, true); err != nil {
		return c.Credentials, err
	}
	return c.Credentials, nil
}

// AddBookmark adds a highlight at range for a chapter.
func (c *MobileClient) AddBookmark(ctx context.Context, bookID string, chapterUID int, rng, markText string) error {
	body := map[string]any{
		"bookId":     bookID,
		"chapterUid": chapterUID,
		"range":      rng,
		"markText":   markText,
		"type":       1,
		"style":      1,
		"colorStyle": 0,
	}
	return c.call(ctx, http.MethodPost, "/book/addBookmark", body, nil)
}

// AddReview adds a private/public thought. Empty rng/abstract omit the
// corresponding optional fields.
func (c *MobileClient) AddReview(ctx context.Context, bookID, content, rng, abstract string, chapterUID int, private bool) error {
	body := map[string]any{
		"bookId":  bookID,
		"content": content,
		"type":    1,
	}
	if private {
		body["isPrivate"] = 1
	}
	if rng != "" {
		body["range"] = rng
	}
	if abstract != "" {
		body["abstract"] = abstract
	}
	if chapterUID > 0 {
		body["chapterUid"] = chapterUID
	}
	return c.call(ctx, http.MethodPost, "/review/add", body, nil)
}

func (c *MobileClient) call(ctx context.Context, method, path string, body any, out any) error {
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.accessToken(ctx, attempt > 0)
		if err != nil {
			return err
		}
		data, err := c.request(ctx, method, path, token, body)
		if err != nil {
			if attempt == 0 && strings.Contains(err.Error(), "401") {
				c.mu.Lock()
				c.token = ""
				c.mu.Unlock()
				continue
			}
			return err
		}
		var envelope map[string]any
		if err := json.Unmarshal(data, &envelope); err != nil {
			return fmt.Errorf("WeRead mobile %s: decode response: %w", path, err)
		}
		code := intValue(envelope["errCode"])
		if attempt == 0 && (code == -2012 || code == 401) {
			c.mu.Lock()
			c.token = ""
			c.mu.Unlock()
			continue
		}
		if code != 0 {
			msg := stringValue(envelope["errMsg"])
			if code == -2041 {
				msg = "WeRead requires human verification in an official client (-2041)"
			}
			return &APIError{Path: path, Code: code, Message: msg}
		}
		if out != nil {
			raw, _ := json.Marshal(envelope)
			if err := json.Unmarshal(raw, out); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("WeRead mobile %s: authentication rejected after refresh", path)
}

func (c *MobileClient) accessToken(ctx context.Context, force bool) (string, error) {
	c.mu.Lock()
	if !force && c.token != "" {
		token := c.token
		c.mu.Unlock()
		return token, nil
	}
	c.mu.Unlock()

	timestamp := nowMillis()
	random := loginRandomInt(1000)
	body := map[string]any{
		"deviceId":     c.Credentials.DeviceID,
		"deviceName":   deviceName,
		"inBackground": 0,
		"kickType":     1,
		"random":       random,
		"refCgi":       "",
		"refreshToken": c.Credentials.RefreshToken,
		"signature":    signLogin(c.Credentials.DeviceID, timestamp, random),
		"timestamp":    timestamp,
		"trackId":      "",
		"deviceType":   3,
	}
	data, err := c.rawRequest(ctx, http.MethodPost, "/login", "", body)
	if err != nil {
		return "", fmt.Errorf("WeRead token refresh: %w", err)
	}
	var result struct {
		VID          any    `json:"vid"`
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
		ErrCode      any    `json:"errCode"`
		ErrMsg       string `json:"errMsg"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return "", err
	}
	if result.AccessToken == "" {
		return "", fmt.Errorf("WeRead token refresh failed: %v %s", result.ErrCode, result.ErrMsg)
	}
	refreshToken := result.RefreshToken
	if refreshToken == "" {
		refreshToken = c.Credentials.RefreshToken
	}
	vid := scalarString(result.VID)
	if vid != "" {
		c.Credentials.VID = vid
	}
	c.Credentials.AccessToken = result.AccessToken
	c.Credentials.RefreshToken = refreshToken
	c.mu.Lock()
	c.token = result.AccessToken
	c.mu.Unlock()
	if c.CredentialsPath != "" {
		_ = SaveCredentials(c.CredentialsPath, c.Credentials)
	}
	return result.AccessToken, nil
}

func (c *MobileClient) request(ctx context.Context, method, path, token string, body any) ([]byte, error) {
	return c.rawRequest(ctx, method, path, token, body)
}

func (c *MobileClient) rawRequest(ctx context.Context, method, path, token string, body any) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = strings.NewReader(string(data))
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint(path), reader)
	if err != nil {
		return nil, err
	}
	for k, v := range deviceHeaders {
		req.Header.Set(k, v)
	}
	if token != "" {
		req.Header.Set("vid", c.Credentials.VID)
		req.Header.Set("accessToken", token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return data, fmt.Errorf("HTTP 401")
	}
	if resp.StatusCode >= 500 {
		return data, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return data, nil
}

// APIError is a business-level WeRead API error.
type APIError struct {
	Path    string
	Code    int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("WeRead %s: errCode %d %s", e.Path, e.Code, e.Message)
}

func intValue(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		var n int
		fmt.Sscan(x, &n)
		return n
	default:
		return 0
	}
}

func stringValue(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
