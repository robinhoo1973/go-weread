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
	if path == "" {
		path = CredentialsPath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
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
