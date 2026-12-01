package weread

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Credentials are the mobile/E-Ink login credentials returned by WeRead.
// They are compatible with weread-omni's credential store.
type Credentials struct {
	VID          string `json:"vid"`
	AccessToken  string `json:"accessToken,omitempty"`
	RefreshToken string `json:"refreshToken"`
	DeviceID     string `json:"deviceId"`
}

// CredentialsPath returns $WEREAD_CONFIG_DIR/credentials.json or the
// standard ~/.config/weread/credentials.json.
func CredentialsPath() string {
	if dir := strings.TrimSpace(os.Getenv("WEREAD_CONFIG_DIR")); dir != "" {
		return filepath.Join(dir, "credentials.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "weread", "credentials.json")
}

// LoadCredentials reads a credentials file.
func LoadCredentials(path string) (*Credentials, error) {
	explicit := path != ""
	if path == "" {
		path = CredentialsPath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !explicit {
			if legacy, legacyErr := loadLegacyCredentials(); legacyErr == nil {
				return legacy, nil
			}
		}
		return nil, err
	}
	var c Credentials
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("decode credentials: %w", err)
	}
	if c.VID == "" || c.RefreshToken == "" || c.DeviceID == "" {
		return nil, fmt.Errorf("incomplete credentials in %s", path)
	}
	return &c, nil
}

// loadLegacyCredentials reads the weread-omni E-Ink account store so existing
// users do not need to scan again after upgrading to go-weread.
func loadLegacyCredentials() (*Credentials, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	accounts := []string{}
	if account := strings.TrimSpace(os.Getenv("WEREAD_ACCOUNT")); account != "" {
		accounts = append(accounts, account)
	}
	if len(accounts) == 0 || accounts[0] != "default" {
		accounts = append(accounts, "default")
	}
	roots := []string{}
	if dir := strings.TrimSpace(os.Getenv("WEREAD_CONFIG_DIR")); dir != "" {
		roots = append(roots, dir)
	}
	roots = append(roots, filepath.Join(home, ".config", "weread"))
	for _, root := range roots {
		for _, account := range accounts {
			for _, base := range []string{root, filepath.Join(root, "accounts")} {
				path := filepath.Join(base, account, "clients", "eink.json")
				data, err := os.ReadFile(path)
				if err != nil {
					continue
				}
				var doc struct {
					Eink Credentials `json:"eink"`
				}
				if json.Unmarshal(data, &doc) != nil {
					continue
				}
				c := doc.Eink
				if c.VID != "" && c.RefreshToken != "" && c.DeviceID != "" {
					return &c, nil
				}
			}
		}
	}
	return nil, fmt.Errorf("no legacy WeRead credentials")
}

// SaveCredentials writes a credentials file atomically with mode 0600.
func SaveCredentials(path string, c Credentials) error {
	if path == "" {
		path = CredentialsPath()
	}
	if c.VID == "" || c.RefreshToken == "" || c.DeviceID == "" {
		return fmt.Errorf("incomplete credentials")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Chmod(path, 0o600)
}
