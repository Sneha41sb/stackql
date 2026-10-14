package config_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stackql/stackql/internal/stackql/config"
)

func TestGetDefaultLogLevelString(t *testing.T) {
	got := config.GetDefaultLogLevelString()
	if got != "fatal" {
		t.Errorf("GetDefaultLogLevelString() = %q, want %q", got, "fatal")
	}
}

func TestGetDefaultErrorPresentationString(t *testing.T) {
	got := config.GetDefaultErrorPresentationString()
	if got != "stderr" {
		t.Errorf("GetDefaultErrorPresentationString() = %q, want %q", got, "stderr")
	}
}

func TestGetDefaultKeyFilePath(t *testing.T) {
	got := config.GetDefaultKeyFilePath()
	if got != "" {
		t.Errorf("GetDefaultKeyFilePath() = %q, want empty string", got)
	}
}

func TestGetDefaultViperConfigFileName(t *testing.T) {
	got := config.GetDefaultViperConfigFileName()
	if got != ".stackqlrc" {
		t.Errorf("GetDefaultViperConfigFileName() = %q, want %q", got, ".stackqlrc")
	}
}

func TestGetDefaultProviderCacheDirFileMode(t *testing.T) {
	got := config.GetDefaultProviderCacheDirFileMode()
	expected := uint32(0755)
	if runtime.GOOS == "windows" {
		expected = 0777
	}
	if got != expected {
		t.Errorf("GetDefaultProviderCacheDirFileMode() = %d, want %d", got, expected)
	}
}

func TestCreateDirIfNotExists_CreatesDirectory(t *testing.T) {
	tmpDir := t.TempDir()
	newDir := filepath.Join(tmpDir, "newsubdir")

	err := config.CreateDirIfNotExists(newDir, 0755)
	if err != nil {
		t.Fatalf("CreateDirIfNotExists() error = %v", err)
	}

	info, err := os.Stat(newDir)
	if err != nil {
		t.Fatalf("directory was not created: %v", err)
	}
	if !info.IsDir() {
		t.Error("path exists but is not a directory")
	}
}

func TestCreateDirIfNotExists_ExistingDirectory(t *testing.T) {
	tmpDir := t.TempDir()

	err := config.CreateDirIfNotExists(tmpDir, 0755)
	if err != nil {
		t.Fatalf("CreateDirIfNotExists() error = %v", err)
	}
}

func TestCreateDirIfNotExists_NestedDirectory(t *testing.T) {
	// CreateDirIfNotExists uses os.Mkdir (not MkdirAll), so it cannot create
	// intermediate directories.  It returns an error when the parent is missing.
	tmpDir := t.TempDir()
	newDir := filepath.Join(tmpDir, "a", "b", "c")

	err := config.CreateDirIfNotExists(newDir, 0755)
	if err == nil {
		t.Error("expected error for nested directory creation with missing parents")
	}
}

func TestConstantsExported(t *testing.T) {
	// These are unexported but we can verify through functions
	// that use them
	root := config.GetDefaultApplicationFilesRoot()
	if !strings.Contains(root, ".stackql") {
		t.Errorf("GetDefaultApplicationFilesRoot() = %q, should contain .stackql", root)
	}

	configPath := config.GetDefaultConfigFilePath()
	if !strings.Contains(configPath, ".stackqlrc") {
		t.Errorf("GetDefaultConfigFilePath() = %q, should contain .stackqlrc", configPath)
	}
}