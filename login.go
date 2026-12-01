package weread

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultMobileBase = "https://i.weread.qq.com"
	defaultOpenBase   = "https://open.weixin.qq.com"
	defaultLongBase   = "https://long.open.weixin.qq.com"
	wxAppID           = "wxab9b71ad2b90ff34"
	wxScope           = "snsapi_userinfo,snsapi_timeline,snsapi_friend"
	deviceUA          = "WeRead/2.1.2 WRBrand/Onyx wr_eink Dalvik/2.1.0 (Linux; U; Android 11; BOOX Build/onyx)"
	deviceName        = "BOOX"
)

var deviceHeaders = map[string]string{
	"User-Agent": deviceUA,
	"baseapi":    "30",
	"appver":     "2.1.2.10245900",
	"basever":    "2.1.2.10245900",
	"osver":      "11",
	"channelId":  "900",
}

// LoginOptions configures QR login. Zero values use WeRead production
// endpoints.
type LoginOptions struct {
	BaseURL         string
	WeChatBaseURL   string
	LongBaseURL     string
	HTTPClient      *http.Client
	DeviceID        string
	CredentialsPath string
	Timeout         time.Duration
}

func (o LoginOptions) base() string {
	if o.BaseURL != "" {
		return strings.TrimRight(o.BaseURL, "/")
	}
	return defaultMobileBase
}

func (o LoginOptions) openBase() string {
	if o.WeChatBaseURL != "" {
		return strings.TrimRight(o.WeChatBaseURL, "/")
	}
	return defaultOpenBase
}

func (o LoginOptions) longBase() string {
	if o.LongBaseURL != "" {
		return strings.TrimRight(o.LongBaseURL, "/")
	}
	return defaultLongBase
}

func (o LoginOptions) client() *http.Client {
	if o.HTTPClient != nil {
		return o.HTTPClient
	}
	return &http.Client{Timeout: 70 * time.Second}
}

func (o LoginOptions) timeout() time.Duration {
	if o.Timeout > 0 {
		return o.Timeout
	}
	return 5 * time.Minute
}

// LoginSession streams the QR code and completes after the user confirms the
// scan in WeChat.
type LoginSession struct {
	opts LoginOptions
	mu   sync.Mutex
	qr   []string
	err  error
	cred *Credentials
	done chan struct{}
	stop context.CancelFunc
}

// StartLogin begins a QR login. It returns immediately; QR() becomes
// available as soon as the ticket is fetched.
func StartLogin(ctx context.Context, opts LoginOptions) (*LoginSession, error) {
	runCtx, cancel := context.WithTimeout(ctx, opts.timeout())
	l := &LoginSession{opts: opts, done: make(chan struct{}), stop: cancel}
	go l.run(runCtx)
	return l, nil
}

// Login is the blocking convenience form of StartLogin.
func Login(ctx context.Context, opts LoginOptions) (*Credentials, error) {
	l, err := StartLogin(ctx, opts)
	if err != nil {
		return nil, err
	}
	select {
	case <-l.Done():
		if err := l.Err(); err != nil {
			return nil, err
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.cred, nil
	case <-ctx.Done():
		l.Stop()
		return nil, ctx.Err()
	}
}

func (l *LoginSession) run(ctx context.Context) {
	defer close(l.done)
	defer l.stop()
	deviceID := l.opts.DeviceID
	if deviceID == "" {
		deviceID = newDeviceID()
	}
	confirmURL, uuid, err := l.requestQR(ctx)
	if err != nil {
		l.setErr(err)
		return
	}
	lines, err := QRLines(confirmURL)
	if err != nil {
		l.setErr(err)
		return
	}
	l.mu.Lock()
	l.qr = lines
	l.mu.Unlock()
	code, err := l.pollCode(ctx, uuid)
	if err != nil {
		l.setErr(err)
		return
	}
	creds, err := l.exchange(ctx, code, deviceID)
	if err != nil {
		l.setErr(err)
		return
	}
	path := l.opts.CredentialsPath
	if err := SaveCredentials(path, *creds); err != nil {
		l.setErr(err)
		return
	}
	l.mu.Lock()
	l.cred = creds
	l.mu.Unlock()
}

func (l *LoginSession) setErr(err error) {
	l.mu.Lock()
	l.err = err
	l.mu.Unlock()
}

// QR returns the current half-block QR rows.
func (l *LoginSession) QR() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.qr...)
}

// Done is closed when the login finishes or fails.
func (l *LoginSession) Done() <-chan struct{} { return l.done }

// Err returns the terminal error, if any.
func (l *LoginSession) Err() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
}

// Credentials returns the credentials after a successful login.
func (l *LoginSession) Credentials() *Credentials {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cred == nil {
		return nil
	}
	c := *l.cred
	return &c
}

// ErrorText returns a user-facing explanation for the last error.
func (l *LoginSession) ErrorText() string {
	if err := l.Err(); err != nil {
		if help := LoginFailureHelp(err.Error()); help != "" {
			return help
		}
		return err.Error()
	}
	return ""
}

// Stop cancels the login and the pending QR poll.
func (l *LoginSession) Stop() {
	l.mu.Lock()
	if l.stop != nil {
		l.stop()
	}
	l.mu.Unlock()
}

func (l *LoginSession) requestQR(ctx context.Context) (string, string, error) {
	ticketURL := l.opts.base() + "/wxticket?nonceStr=weread"
	var ticket struct {
		Signature any `json:"signature"`
		TimeStamp any `json:"timeStamp"`
	}
	if err := getJSON(ctx, l.opts.client(), ticketURL, deviceHeaders, &ticket); err != nil {
		return "", "", fmt.Errorf("WeRead QR ticket: %w", err)
	}
	signature, ok := ticket.Signature.(string)
	if !ok || signature == "" {
		return "", "", fmt.Errorf("WeRead QR ticket: missing signature")
	}
	timestamp := scalarString(ticket.TimeStamp)
	values := url.Values{}
	values.Set("appid", wxAppID)
	values.Set("noncestr", "weread")
	values.Set("timestamp", timestamp)
	values.Set("scope", wxScope)
	values.Set("signature", signature)
	qrURL := l.opts.openBase() + "/connect/sdk/qrconnect?" + values.Encode()
	var qr struct {
		ErrCode int    `json:"errcode"`
		UUID    string `json:"uuid"`
	}
	if err := getJSON(ctx, l.opts.client(), qrURL, map[string]string{"User-Agent": deviceUA}, &qr); err != nil {
		return "", "", fmt.Errorf("WeChat qrconnect: %w", err)
	}
	if qr.ErrCode != 0 || qr.UUID == "" {
		return "", "", fmt.Errorf("WeChat qrconnect: errcode %d", qr.ErrCode)
	}
	return "https://open.weixin.qq.com/connect/confirm?uuid=" + url.QueryEscape(qr.UUID), qr.UUID, nil
}

func (l *LoginSession) pollCode(ctx context.Context, uuid string) (string, error) {
	last := ""
	for {
		values := url.Values{}
		values.Set("f", "json")
		values.Set("uuid", uuid)
		if last != "" {
			values.Set("last", last)
		}
		pollURL := l.opts.longBase() + "/connect/l/qrconnect?" + values.Encode()
		var result struct {
			ErrCode int    `json:"wx_errcode"`
			Code    string `json:"wx_code"`
		}
		if err := getJSON(ctx, l.opts.client(), pollURL, map[string]string{"User-Agent": "Mozilla/5.0"}, &result); err != nil {
			return "", fmt.Errorf("WeChat QR poll: %w", err)
		}
		switch result.ErrCode {
		case 405:
			if result.Code == "" {
				return "", fmt.Errorf("WeChat QR confirmation omitted wx_code")
			}
			return result.Code, nil
		case 404:
			// scanned, not confirmed; keep polling
		case 402:
			return "", fmt.Errorf("QR expired — rerun login")
		case 403:
			return "", fmt.Errorf("QR login declined in WeChat — rerun login")
		case 408:
			// waiting; fall through to delay
		default:
			return "", fmt.Errorf("WeChat QR poll returned status %d", result.ErrCode)
		}
		last = fmt.Sprint(result.ErrCode)
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(800 * time.Millisecond):
		}
	}
}

func (l *LoginSession) exchange(ctx context.Context, code, deviceID string) (*Credentials, error) {
	timestamp := nowMillis()
	random := loginRandomInt(1000)
	body := map[string]any{
		"appFirstInstall": 1,
		"code":            code,
		"deviceId":        deviceID,
		"deviceName":      deviceName,
		"installId":       "eink31" + randomDigits(26),
		"isAutoLogout":    0,
		"isFromQrcode":    1,
		"random":          random,
		"signature":       signLogin(deviceID, timestamp, random),
		"timestamp":       timestamp,
		"trackId":         "",
		"deviceType":      3,
	}
	var result struct {
		VID          any `json:"vid"`
		AccessToken  string
		RefreshToken string
		ErrCode      any `json:"errCode"`
		ErrMsg       string
	}
	if err := postJSON(ctx, l.opts.client(), l.opts.base()+"/login", deviceHeaders, body, &result); err != nil {
		return nil, fmt.Errorf("WeRead QR login: %w", err)
	}
	vid := scalarString(result.VID)
	if vid == "" || result.AccessToken == "" || result.RefreshToken == "" {
		return nil, fmt.Errorf("WeRead QR login failed: %v %s", result.ErrCode, result.ErrMsg)
	}
	return &Credentials{VID: vid, AccessToken: result.AccessToken, RefreshToken: result.RefreshToken, DeviceID: deviceID}, nil
}

func nowMillis() int64 { return time.Now().UnixMilli() }

func scalarString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatInt(int64(x), 10)
	case json.Number:
		return x.String()
	case nil:
		return ""
	default:
		return fmt.Sprint(x)
	}
}

func signLogin(deviceID string, timestamp int64, random int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d%s%d", timestamp, deviceID, random)))
	return hex.EncodeToString(sum[:])
}

func newDeviceID() string {
	return "eink334691225" + randomDigits(19)
}

func randomDigits(n int) string {
	const digits = "0123456789"
	out := make([]byte, n)
	for i := range out {
		v, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			out[i] = '0'
			continue
		}
		out[i] = digits[v.Int64()]
	}
	return string(out)
}

func loginRandomInt(max int) int {
	if max <= 0 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(max)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}

func getJSON(ctx context.Context, client *http.Client, rawURL string, headers map[string]string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return doJSON(client, req, out)
}

func postJSON(ctx context.Context, client *http.Client, rawURL string, headers map[string]string, body any, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, strings.NewReader(string(data)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return doJSON(client, req, out)
}

func doJSON(client *http.Client, req *http.Request, out any) error {
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode JSON: %w", err)
	}
	return nil
}
