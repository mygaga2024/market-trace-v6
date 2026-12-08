package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadTushareTokenFromSecureFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tushare.json")
	if err := os.WriteFile(path, []byte(`{"token":"secret-token"}`), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	token, err := LoadTushareTokenFromFile(path)
	if err != nil {
		t.Fatalf("LoadTushareTokenFromFile() error = %v", err)
	}
	if token != "secret-token" {
		t.Fatalf("token = %q", token)
	}
}

func TestLoadTushareTokenRejectsInsecureFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tushare.json")
	if err := os.WriteFile(path, []byte(`{"token":"secret-token"}`), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if _, err := LoadTushareTokenFromFile(path); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("error = %v, want permission error", err)
	}
}
