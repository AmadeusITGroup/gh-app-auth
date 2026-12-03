package cmd

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AmadeusITGroup/gh-app-auth/pkg/config"
	"github.com/AmadeusITGroup/gh-app-auth/pkg/jwt"
	"github.com/AmadeusITGroup/gh-app-auth/pkg/secrets"
	"github.com/zalando/go-keyring"
)

// generateTestRSAKey generates a test RSA private key in PEM format
func generateTestRSAKey(t *testing.T) string {
	t.Helper()

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("Failed to generate RSA key: %v", err)
	}

	privateKeyPEM := &pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(privateKey),
	}

	return string(pem.EncodeToMemory(privateKeyPEM))
}

func TestNewSetupCmd(t *testing.T) {
	cmd := NewSetupCmd()

	if cmd == nil {
		t.Fatal("NewSetupCmd() returned nil")
	}

	if cmd.Use != "setup" {
		t.Errorf("Expected Use to be 'setup', got %q", cmd.Use)
	}

	// Check required flags exist
	if cmd.Flags().Lookup("app-id") == nil {
		t.Error("Expected --app-id flag to be defined")
	}

	if cmd.Flags().Lookup("patterns") == nil {
		t.Error("Expected --patterns flag to be defined")
	}

	if cmd.Flags().Lookup("key-file") == nil {
		t.Error("Expected --key-file flag to be defined")
	}
}

func TestValidateSetupInputs(t *testing.T) {
	tests := []struct {
		name           string
		appID          int64
		clientID       string
		patterns       []string
		useKeyring     bool
		useFilesystem  bool
		keyFile        string
		wantErr        bool
		wantKeyring    bool
		expectedErr    error
		ghAppKeyEnvVar string
	}{
		{
			name:        "valid inputs with keyring",
			appID:       123456,
			patterns:    []string{"github.com/org/*"},
			useKeyring:  true,
			keyFile:     "",
			wantErr:     false,
			wantKeyring: true,
		},
		{
			name:        "valid inputs with client id",
			clientID:    "Iv1.AbCdEfGhIjKlMn",
			patterns:    []string{"github.com/org/*"},
			useKeyring:  true,
			keyFile:     "",
			wantErr:     false,
			wantKeyring: true,
		},
		{
			name:          "valid inputs with filesystem",
			appID:         123456,
			patterns:      []string{"github.com/org/*"},
			useKeyring:    true,
			useFilesystem: true,
			keyFile:       "",
			wantErr:       false,
			wantKeyring:   false, // filesystem overrides keyring
		},
		{
			name:           "conflicting options",
			appID:          123456,
			patterns:       []string{"github.com/org/*"},
			ghAppKeyEnvVar: "some ssh key",
			useKeyring:     true,
			useFilesystem:  true,
			keyFile:        "some key file",
			wantErr:        true,
			wantKeyring:    false, // filesystem overrides keyring
			expectedErr:    ErrConflictingKeyOptions,
		},
		{
			name:     "invalid app ID - zero without client id",
			appID:    0,
			patterns: []string{"github.com/org/*"},
			wantErr:  true,
		},
		{
			name:     "invalid app ID - negative",
			appID:    -1,
			patterns: []string{"github.com/org/*"},
			wantErr:  true,
		},
		{
			name:     "missing patterns",
			appID:    123456,
			patterns: []string{},
			wantErr:  true,
		},
		{
			name:     "nil patterns",
			appID:    123456,
			patterns: nil,
			wantErr:  true,
		},
		{
			name:     "multiple patterns",
			appID:    123456,
			patterns: []string{"github.com/org1/*", "github.com/org2/*"},
			wantErr:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useKeyring := tt.useKeyring
			useFilesystem := tt.useFilesystem
			keyFile := tt.keyFile
			if tt.ghAppKeyEnvVar != "" {
				t.Setenv("GH_APP_PRIVATE_KEY", tt.ghAppKeyEnvVar)
			} else {
				t.Setenv("GH_APP_PRIVATE_KEY", "")
			}

			err := validateSetupInputs(tt.appID, tt.clientID, tt.patterns, &useKeyring, &useFilesystem, keyFile)

			if tt.wantErr {
				if err == nil {
					t.Error("Expected error but got none")
				}
				if tt.expectedErr != nil && !errors.Is(err, tt.expectedErr) {
					t.Error("Expected error to be ", tt.expectedErr, "got", err)
				}
				return
			}

			if err != nil {
				t.Errorf("Unexpected error: %v", err)
			}

			if useKeyring != tt.wantKeyring {
				t.Errorf("useKeyring = %v, want %v", useKeyring, tt.wantKeyring)
			}
		})
	}
}

func TestGetPrivateKey(t *testing.T) {
	tempDir := t.TempDir()

	t.Run("from environment variable", func(t *testing.T) {
		t.Setenv("GH_APP_PRIVATE_KEY", "test-private-key-content")

		content, path, err := getPrivateKey("")
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		if content != "test-private-key-content" {
			t.Errorf("Content = %q, want %q", content, "test-private-key-content")
		}

		if path != "" {
			t.Errorf("Path = %q, want empty string", path)
		}
	})

	t.Run("from file", func(t *testing.T) {
		// Skip on Windows - file permissions are not enforced the same way
		if isWindows() {
			t.Skip("Skipping on Windows: file permissions not supported")
		}

		// Clear env var
		t.Setenv("GH_APP_PRIVATE_KEY", "")

		keyPath := filepath.Join(tempDir, "test.pem")
		keyContent := "-----BEGIN RSA PRIVATE KEY-----\ntest\n-----END RSA PRIVATE KEY-----"
		if err := os.WriteFile(keyPath, []byte(keyContent), 0600); err != nil {
			t.Fatalf("Failed to create test key file: %v", err)
		}

		content, path, err := getPrivateKey(keyPath)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		if content != keyContent {
			t.Errorf("Content mismatch")
		}

		if path != keyPath {
			t.Errorf("Path = %q, want %q", path, keyPath)
		}
	})

	t.Run("missing key", func(t *testing.T) {
		t.Setenv("GH_APP_PRIVATE_KEY", "")

		_, _, err := getPrivateKey("")
		if err == nil {
			t.Error("Expected error for missing key")
		}
	})

	t.Run("nonexistent file", func(t *testing.T) {
		t.Setenv("GH_APP_PRIVATE_KEY", "")

		_, _, err := getPrivateKey("/nonexistent/key.pem")
		if err == nil {
			t.Error("Expected error for nonexistent file")
		}
	})
}

func TestValidateKeyFile(t *testing.T) {
	// Skip on Windows - file permissions are not enforced the same way
	if isWindows() {
		t.Skip("Skipping on Windows: file permissions not supported")
	}

	tempDir := t.TempDir()

	t.Run("valid key file with 0600", func(t *testing.T) {
		keyPath := filepath.Join(tempDir, "valid.pem")
		if err := os.WriteFile(keyPath, []byte("test"), 0600); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}

		err := validateKeyFile(keyPath)
		if err != nil {
			t.Errorf("Unexpected error: %v", err)
		}
	})

	t.Run("valid key file with 0400", func(t *testing.T) {
		keyPath := filepath.Join(tempDir, "readonly.pem")
		if err := os.WriteFile(keyPath, []byte("test"), 0400); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}

		err := validateKeyFile(keyPath)
		if err != nil {
			t.Errorf("Unexpected error: %v", err)
		}
	})

	t.Run("file with overly permissive permissions", func(t *testing.T) {
		keyPath := filepath.Join(tempDir, "bad-perms.pem")
		if err := os.WriteFile(keyPath, []byte("test"), 0644); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}

		err := validateKeyFile(keyPath)
		if err == nil {
			t.Error("Expected error for overly permissive file")
		}
	})

	t.Run("nonexistent file", func(t *testing.T) {
		err := validateKeyFile("/nonexistent/key.pem")
		if err == nil {
			t.Error("Expected error for nonexistent file")
		}
	})
}

func TestCreateGitHubApp(t *testing.T) {
	tests := []struct {
		name           string
		appID          int64
		clientID       string
		appName        string
		installationID int64
		patterns       []string
		priority       int
		wantName       string
		wantClientID   string
		wantErr        bool
	}{
		{
			name:           "with custom name",
			appID:          123456,
			appName:        "My App",
			installationID: 789,
			patterns:       []string{"github.com/org/*"},
			priority:       5,
			wantName:       "My App",
			wantErr:        false, // No validation in createGitHubApp anymore
		},
		{
			name:           "with default name",
			appID:          123456,
			appName:        "",
			installationID: 789,
			patterns:       []string{"github.com/org/*"},
			priority:       5,
			wantName:       "GitHub App 123456",
			wantErr:        false, // No validation in createGitHubApp anymore
		},
		{
			name:           "with client id default name",
			clientID:       "Iv1.AbCdEfGhIjKlMn",
			appName:        "",
			installationID: 789,
			patterns:       []string{"github.com/org/*"},
			priority:       5,
			wantName:       "GitHub App Iv1.AbCdEfGhIjKlMn",
			wantClientID:   "Iv1.AbCdEfGhIjKlMn",
			wantErr:        false,
		},
		{
			name:           "with multiple patterns",
			appID:          123456,
			appName:        "Test",
			installationID: 789,
			patterns:       []string{"github.com/org1/*", "github.com/org2/*"},
			priority:       10,
			wantName:       "Test",
			wantErr:        false, // No validation in createGitHubApp anymore
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := createGitHubApp(tt.appID, tt.clientID, tt.appName, tt.installationID, tt.patterns, tt.priority)

			if app.Name != tt.wantName {
				t.Errorf("Name = %q, want %q", app.Name, tt.wantName)
			}

			if app.AppID != tt.appID {
				t.Errorf("AppID = %d, want %d", app.AppID, tt.appID)
			}

			if app.ClientID != tt.wantClientID {
				t.Errorf("ClientID = %q, want %q", app.ClientID, tt.wantClientID)
			}

			if app.InstallationID != tt.installationID {
				t.Errorf("InstallationID = %d, want %d", app.InstallationID, tt.installationID)
			}

			if len(app.Patterns) != len(tt.patterns) {
				t.Errorf("Patterns length = %d, want %d", len(app.Patterns), len(tt.patterns))
			}

			if app.Priority != tt.priority {
				t.Errorf("Priority = %d, want %d", app.Priority, tt.priority)
			}
		})
	}
}

func TestExpandPath(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		wantHome bool // should expand to home directory
	}{
		{
			name:     "tilde expansion",
			path:     "~/.ssh/key.pem",
			wantHome: true,
		},
		// Note: "tilde only" test removed - expandPath uses filepath.Abs which
		// doesn't handle bare "~" consistently across platforms
		{
			name:     "absolute path",
			path:     "/tmp/key.pem",
			wantHome: false,
		},
		{
			name:     "relative path - converted to absolute",
			path:     "./key.pem",
			wantHome: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expanded, err := expandPath(tt.path)
			if err != nil {
				t.Errorf("Unexpected error: %v", err)
				return
			}

			if tt.wantHome {
				homeDir, _ := os.UserHomeDir()
				// Should start with home directory
				if expanded == tt.path {
					t.Error("Path was not expanded")
				}
				// Basic check that it contains home dir
				if homeDir != "" && expanded[:len(homeDir)] != homeDir {
					t.Errorf("Expanded path %q does not start with home %q", expanded, homeDir)
				}
			} else {
				// expandPath calls filepath.Abs for non-tilde paths, so they become absolute
				if !filepath.IsAbs(expanded) {
					t.Errorf("Expected absolute path, got: %q", expanded)
				}
				// For absolute paths, should be unchanged
				if filepath.IsAbs(tt.path) && expanded != tt.path {
					t.Errorf("Absolute path was modified: got %q, want %q", expanded, tt.path)
				}
			}
		})
	}
}

func TestGenerateJWTForSetup(t *testing.T) {
	validKey := generateTestRSAKey(t)

	t.Run("valid JWT generation with app ID", func(t *testing.T) {
		token, err := generateJWTForSetup(123456, validKey)
		if err != nil {
			t.Errorf("Unexpected error: %v", err)
		}
		if token == "" {
			t.Error("Expected non-empty token")
		}
	})

	t.Run("valid JWT generation with client ID", func(t *testing.T) {
		token, err := generateJWTForSetup("Iv1.AbCdEfGhIjKlMn", validKey)
		if err != nil {
			t.Errorf("Unexpected error: %v", err)
		}
		if token == "" {
			t.Error("Expected non-empty token")
		}

		// Verify the token contains the client ID as the issuer
		gen := jwt.NewGenerator()
		claims, err := gen.GetTokenClaims(token)
		if err != nil {
			t.Fatalf("Failed to get token claims: %v", err)
		}
		iss, ok := claims["iss"].(string)
		if !ok || iss != "Iv1.AbCdEfGhIjKlMn" {
			t.Errorf("Token iss = %v (%T), want string Iv1.AbCdEfGhIjKlMn", claims["iss"], claims["iss"])
		}
	})

	t.Run("invalid key format", func(t *testing.T) {
		_, err := generateJWTForSetup(123456, "invalid-key-content")
		if err == nil {
			t.Error("Expected error for invalid key")
		}
	})

	t.Run("empty key", func(t *testing.T) {
		_, err := generateJWTForSetup(123456, "")
		if err == nil {
			t.Error("Expected error for empty key")
		}
	})
}

func TestConfigureAppStorage(t *testing.T) {
	tempDir := t.TempDir()
	keyPath := filepath.Join(tempDir, "test.pem")
	keyContent := "test-private-key-content"

	if err := os.WriteFile(keyPath, []byte(keyContent), 0600); err != nil {
		t.Fatalf("Failed to create test key: %v", err)
	}

	t.Run("filesystem storage", func(t *testing.T) {
		app := &config.GitHubApp{
			Name:           "Test App",
			AppID:          123456,
			InstallationID: 789,
			Patterns:       []string{"github.com/test/*"},
		}

		backend, err := configureAppStorage(app, keyContent, keyPath, false)

		if err != nil {
			t.Errorf("Unexpected error: %v", err)
		}

		if backend != secrets.StorageBackendFilesystem {
			t.Errorf("Backend = %v, want %v", backend, secrets.StorageBackendFilesystem)
		}

		if app.PrivateKeyPath != keyPath {
			t.Errorf("PrivateKeyPath = %q, want %q", app.PrivateKeyPath, keyPath)
		}

		if app.PrivateKeySource != config.PrivateKeySourceFilesystem {
			t.Errorf("PrivateKeySource = %v, want %v", app.PrivateKeySource, config.PrivateKeySourceFilesystem)
		}
	})

	t.Run("filesystem without key file", func(t *testing.T) {
		app := &config.GitHubApp{
			Name:           "Test App",
			AppID:          123456,
			InstallationID: 789,
			Patterns:       []string{"github.com/test/*"},
		}

		_, err := configureAppStorage(app, keyContent, "", false)

		if err == nil {
			t.Error("Expected error when filesystem storage without key file")
		}
	})

	t.Run("keyring storage", func(t *testing.T) {
		app := &config.GitHubApp{
			Name:           "Test App",
			AppID:          123456,
			InstallationID: 789,
			Patterns:       []string{"github.com/test/*"},
		}

		// Keyring may or may not be available, so we just test that it doesn't panic
		// and returns a valid backend type
		backend, err := configureAppStorage(app, keyContent, keyPath, true)

		// If keyring is available, it should succeed
		// If not, it might fail gracefully
		if err == nil {
			if backend != secrets.StorageBackendKeyring && backend != secrets.StorageBackendFilesystem {
				t.Errorf("Unexpected backend: %v", backend)
			}
		}
		// Error is acceptable if keyring is not available
	})
}

func TestSaveAppConfiguration(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config.yml")

	// Set config path via environment
	original := os.Getenv("GH_APP_AUTH_CONFIG")
	defer func() {
		if original != "" {
			os.Setenv("GH_APP_AUTH_CONFIG", original)
		} else {
			os.Unsetenv("GH_APP_AUTH_CONFIG")
		}
	}()
	os.Setenv("GH_APP_AUTH_CONFIG", configPath)

	t.Run("save new app", func(t *testing.T) {
		cfg := &config.Config{
			Version:    "1.0",
			GitHubApps: []config.GitHubApp{},
		}

		app := &config.GitHubApp{
			Name:             "Test App",
			AppID:            123456,
			InstallationID:   789,
			Patterns:         []string{"github.com/test/*"},
			PrivateKeySource: config.PrivateKeySourceFilesystem,
			PrivateKeyPath:   "/tmp/key.pem",
		}

		err := saveAppConfiguration(cfg, app)

		if err != nil {
			t.Errorf("Unexpected error: %v", err)
		}

		if len(cfg.GitHubApps) != 1 {
			t.Errorf("Expected 1 app, got %d", len(cfg.GitHubApps))
		}

		if cfg.GitHubApps[0].Name != "Test App" {
			t.Errorf("App name = %q, want %q", cfg.GitHubApps[0].Name, "Test App")
		}

		// Verify file was created
		if _, err := os.Stat(configPath); os.IsNotExist(err) {
			t.Error("Config file was not created")
		}
	})

	t.Run("update existing app merges patterns", func(t *testing.T) {
		// Load the previously saved config
		cfg, err := config.Load()
		if err != nil {
			t.Fatalf("Failed to load config: %v", err)
		}

		// Update the app with same AppID and InstallationID but different pattern
		app := &config.GitHubApp{
			Name:             "Test App Updated",
			AppID:            123456, // Same ID
			InstallationID:   789,    // Same InstallationID - patterns should merge
			Patterns:         []string{"github.com/updated/*"},
			PrivateKeySource: config.PrivateKeySourceFilesystem,
			PrivateKeyPath:   "/tmp/key.pem",
		}

		err = saveAppConfiguration(cfg, app)

		if err != nil {
			t.Errorf("Unexpected error: %v", err)
		}

		// Should still have 1 app (updated, not added)
		if len(cfg.GitHubApps) != 1 {
			t.Errorf("Expected 1 app, got %d", len(cfg.GitHubApps))
		}

		// Patterns should be merged (original + new)
		if len(cfg.GitHubApps[0].Patterns) != 2 {
			t.Errorf("Expected 2 patterns (merged), got %d: %v", len(cfg.GitHubApps[0].Patterns), cfg.GitHubApps[0].Patterns)
		}

		// Name should be updated
		if cfg.GitHubApps[0].Name != "Test App Updated" {
			t.Errorf("Name not updated: got %q, want %q", cfg.GitHubApps[0].Name, "Test App Updated")
		}
	})
}

func TestSetupRun_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config.yml")
	keyPath := filepath.Join(tempDir, "test-key.pem")

	// Generate valid test key
	testKey := generateTestRSAKey(t)
	if err := os.WriteFile(keyPath, []byte(testKey), 0600); err != nil {
		t.Fatalf("Failed to write test key: %v", err)
	}

	t.Setenv("GH_APP_AUTH_CONFIG", configPath)

	t.Run("setup validates required inputs", func(t *testing.T) {
		// This test validates that the setup flow is reached and validates inputs
		// Full integration would require keyring/filesystem mocking
		t.Skip("Full integration test requires keyring setup")
	})

	t.Run("setup with invalid app ID", func(t *testing.T) {
		// Clear config
		os.Remove(configPath)

		cmd := NewSetupCmd()
		cmd.Flags().Set("app-id", "0")
		cmd.Flags().Set("key-file", keyPath)
		cmd.Flags().Set("patterns", "github.com/testorg/*")

		err := cmd.Execute()
		if err == nil {
			t.Error("Expected error for invalid app ID")
		}
	})

	t.Run("setup with missing pattern", func(t *testing.T) {
		// Clear config
		os.Remove(configPath)

		cmd := NewSetupCmd()
		cmd.Flags().Set("app-id", "123456")
		cmd.Flags().Set("key-file", keyPath)

		err := cmd.Execute()
		if err == nil {
			t.Error("Expected error for missing pattern")
		}
	})

	t.Run("setup with client id recognized as app setup", func(t *testing.T) {
		// Clear config
		os.Remove(configPath)

		cmd := NewSetupCmd()
		cmd.Flags().Set("client-id", "Iv1.AbCdEfGhIjKlMn")
		cmd.Flags().Set("key-file", keyPath)

		// Missing pattern should still be caught, proving client-id is accepted as app setup
		err := cmd.Execute()
		if err == nil {
			t.Error("Expected error for missing pattern")
		}
	})

	t.Run("setup with invalid key file", func(t *testing.T) {
		// Clear config
		os.Remove(configPath)

		cmd := NewSetupCmd()
		cmd.Flags().Set("app-id", "123456")
		cmd.Flags().Set("key-file", "/nonexistent/key.pem")
		cmd.Flags().Set("patterns", "github.com/testorg/*")

		err := cmd.Execute()
		if err == nil {
			t.Error("Expected error for nonexistent key file")
		}
	})

	t.Run("setup with malformed key", func(t *testing.T) {
		// Clear config
		os.Remove(configPath)

		// Create invalid key file
		badKeyPath := filepath.Join(tempDir, "bad-key.pem")
		if err := os.WriteFile(badKeyPath, []byte("not-a-valid-key"), 0600); err != nil {
			t.Fatalf("Failed to write bad key: %v", err)
		}

		cmd := NewSetupCmd()
		cmd.Flags().Set("app-id", "123456")
		cmd.Flags().Set("key-file", badKeyPath)
		cmd.Flags().Set("patterns", "github.com/testorg/*")

		err := cmd.Execute()
		if err == nil {
			t.Error("Expected error for malformed key")
		}
	})

	t.Run("setup with environment variable key should not fail validation", func(t *testing.T) {
		// This test verifies the regression fix where using GH_APP_PRIVATE_KEY
		// environment variable would fail with "private_key_path or private_key_source is required"
		// because validation happened before storage configuration
		os.Remove(configPath)

		// Set environment variable with valid key
		t.Setenv("GH_APP_PRIVATE_KEY", testKey)

		// Test that validation passes when storage is configured
		appID := int64(123456)
		name := "Test App"
		installationID := int64(789012)
		patterns := []string{"github.com/testorg/*"}
		priority := 5

		// Create the app without validation
		app := createGitHubApp(appID, "", name, installationID, patterns, priority)

		// At this point, app should have no PrivateKeySource or PrivateKeyPath set
		if app.PrivateKeySource != "" {
			t.Errorf("Expected empty PrivateKeySource before storage config, got %s", app.PrivateKeySource)
		}

		// Configure storage (simulating the fixed flow)
		homeDir, err := os.UserHomeDir()
		if err != nil {
			t.Fatalf("Failed to get home directory: %v", err)
		}
		configDir := filepath.Join(homeDir, ".config", "gh", "extensions", "gh-app-auth")
		secretMgr := secrets.NewManager(configDir)

		// Try to store the key (will use keyring or filesystem as fallback)
		backend, err := app.SetPrivateKey(secretMgr, testKey)
		if err != nil {
			// It's OK if this fails due to no keyring, just skip the rest
			t.Skipf("Keyring not available for testing: %v", err)
		}

		// After SetPrivateKey, PrivateKeySource should be set
		if app.PrivateKeySource == "" {
			t.Error("Expected PrivateKeySource to be set after SetPrivateKey")
		}

		t.Logf("Storage backend used: %s", backend)

		// Now validation should pass
		if err := app.Validate(); err != nil {
			t.Errorf("Validation failed after storage configuration: %v", err)
		}
	})
}

func TestExtractUniqueOrgs(t *testing.T) {
	tests := []struct {
		name        string
		patterns    []string
		wantOrgs    []OrgPattern
		wantErr     bool
		errContains string
	}{
		{
			name:     "single pattern single org",
			patterns: []string{"github.com/org-a/*"},
			wantOrgs: []OrgPattern{
				{Host: "github.com", Org: "org-a", Pattern: "github.com/org-a/*"},
			},
		},
		{
			name:     "multiple patterns same org",
			patterns: []string{"github.com/org-a/*", "github.com/org-a/repo"},
			wantOrgs: []OrgPattern{
				{Host: "github.com", Org: "org-a", Pattern: "github.com/org-a/*"},
				{Host: "github.com", Org: "org-a", Pattern: "github.com/org-a/repo"},
			},
		},
		{
			name:     "multiple patterns different orgs",
			patterns: []string{"github.com/org-a/*", "github.com/org-b/*"},
			wantOrgs: []OrgPattern{
				{Host: "github.com", Org: "org-a", Pattern: "github.com/org-a/*"},
				{Host: "github.com", Org: "org-b", Pattern: "github.com/org-b/*"},
			},
		},
		{
			name:     "three different orgs",
			patterns: []string{"github.com/org-a/*", "github.com/org-b/*", "github.com/org-c/*"},
			wantOrgs: []OrgPattern{
				{Host: "github.com", Org: "org-a", Pattern: "github.com/org-a/*"},
				{Host: "github.com", Org: "org-b", Pattern: "github.com/org-b/*"},
				{Host: "github.com", Org: "org-c", Pattern: "github.com/org-c/*"},
			},
		},
		{
			name:     "mixed patterns same and different orgs",
			patterns: []string{"github.com/org-a/*", "github.com/org-a/repo1", "github.com/org-b/*"},
			wantOrgs: []OrgPattern{
				{Host: "github.com", Org: "org-a", Pattern: "github.com/org-a/*"},
				{Host: "github.com", Org: "org-a", Pattern: "github.com/org-a/repo1"},
				{Host: "github.com", Org: "org-b", Pattern: "github.com/org-b/*"},
			},
		},
		{
			name:     "enterprise github host",
			patterns: []string{"github.enterprise.com/org-a/*"},
			wantOrgs: []OrgPattern{
				{Host: "github.enterprise.com", Org: "org-a", Pattern: "github.enterprise.com/org-a/*"},
			},
		},
		{
			name:     "multiple enterprise hosts",
			patterns: []string{"github.com/org-a/*", "github.enterprise.com/org-b/*"},
			wantOrgs: []OrgPattern{
				{Host: "github.com", Org: "org-a", Pattern: "github.com/org-a/*"},
				{Host: "github.enterprise.com", Org: "org-b", Pattern: "github.enterprise.com/org-b/*"},
			},
		},
		{
			name:        "empty patterns",
			patterns:    []string{},
			wantErr:     true,
			errContains: "no patterns provided",
		},
		{
			name:        "invalid pattern format",
			patterns:    []string{"invalid-pattern"},
			wantErr:     true,
			errContains: "invalid pattern format",
		},
		{
			name:     "patterns without wildcards",
			patterns: []string{"github.com/org-a/repo1", "github.com/org-b/repo2"},
			wantOrgs: []OrgPattern{
				{Host: "github.com", Org: "org-a", Pattern: "github.com/org-a/repo1"},
				{Host: "github.com", Org: "org-b", Pattern: "github.com/org-b/repo2"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := extractUniqueOrgs(tt.patterns)

			if tt.wantErr {
				if err == nil {
					t.Errorf("extractUniqueOrgs() error = nil, wantErr %v", tt.wantErr)
					return
				}
				if tt.errContains != "" && !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("extractUniqueOrgs() error = %v, should contain %q", err, tt.errContains)
				}
				return
			}

			if err != nil {
				t.Errorf("extractUniqueOrgs() unexpected error = %v", err)
				return
			}

			if len(got) != len(tt.wantOrgs) {
				t.Errorf("extractUniqueOrgs() returned %d orgs, want %d", len(got), len(tt.wantOrgs))
				return
			}

			for i, want := range tt.wantOrgs {
				if got[i].Host != want.Host {
					t.Errorf("extractUniqueOrgs()[%d].Host = %v, want %v", i, got[i].Host, want.Host)
				}
				if got[i].Org != want.Org {
					t.Errorf("extractUniqueOrgs()[%d].Org = %v, want %v", i, got[i].Org, want.Org)
				}
				if got[i].Pattern != want.Pattern {
					t.Errorf("extractUniqueOrgs()[%d].Pattern = %v, want %v", i, got[i].Pattern, want.Pattern)
				}
			}
		})
	}
}

func TestGroupPatternsByOrg(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		wantMap  map[string][]string // org -> patterns
	}{
		{
			name:     "single org multiple patterns",
			patterns: []string{"github.com/org-a/*", "github.com/org-a/repo1"},
			wantMap: map[string][]string{
				"org-a": {"github.com/org-a/*", "github.com/org-a/repo1"},
			},
		},
		{
			name:     "two orgs with patterns",
			patterns: []string{"github.com/org-a/*", "github.com/org-b/*", "github.com/org-a/repo1"},
			wantMap: map[string][]string{
				"org-a": {"github.com/org-a/*", "github.com/org-a/repo1"},
				"org-b": {"github.com/org-b/*"},
			},
		},
		{
			name:     "three different orgs",
			patterns: []string{"github.com/org-a/*", "github.com/org-b/*", "github.com/org-c/*"},
			wantMap: map[string][]string{
				"org-a": {"github.com/org-a/*"},
				"org-b": {"github.com/org-b/*"},
				"org-c": {"github.com/org-c/*"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := groupPatternsByOrg(tt.patterns)

			if len(got) != len(tt.wantMap) {
				t.Errorf("groupPatternsByOrg() returned %d groups, want %d", len(got), len(tt.wantMap))
				return
			}

			for org, wantPatterns := range tt.wantMap {
				gotPatterns, exists := got[org]
				if !exists {
					t.Errorf("groupPatternsByOrg() missing org %q", org)
					continue
				}
				if len(gotPatterns) != len(wantPatterns) {
					t.Errorf("groupPatternsByOrg()[%q] has %d patterns, want %d", org, len(gotPatterns), len(wantPatterns))
				}
			}
		})
	}
}

func TestSetupMultiOrgErrors(t *testing.T) {
	tests := []struct {
		name        string
		patterns    []string
		wantErr     bool
		errContains string
	}{
		{
			name:        "empty patterns should error",
			patterns:    []string{},
			wantErr:     true,
			errContains: "no patterns provided",
		},
		{
			name:        "invalid pattern should error",
			patterns:    []string{"not-a-valid-pattern"},
			wantErr:     true,
			errContains: "invalid pattern",
		},
		{
			name:     "valid single pattern should work",
			patterns: []string{"github.com/org-a/*"},
			wantErr:  false,
		},
		{
			name:     "valid multiple patterns should work",
			patterns: []string{"github.com/org-a/*", "github.com/org-b/*"},
			wantErr:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Test that pattern validation works correctly
			err := validateMultiPatternSetup(tt.patterns)

			if tt.wantErr {
				if err == nil {
					t.Errorf("validateMultiPatternSetup() error = nil, wantErr %v", tt.wantErr)
					return
				}
				if tt.errContains != "" && !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("validateMultiPatternSetup() error = %v, should contain %q", err, tt.errContains)
				}
			} else {
				if err != nil {
					t.Errorf("validateMultiPatternSetup() unexpected error = %v", err)
				}
			}
		})
	}
}

func TestDisplaySetupSuccess(t *testing.T) {
	tests := []struct {
		name            string
		appName         string
		appID           int64
		patterns        []string
		priority        int
		backend         secrets.StorageBackend
		expandedKeyFile string
	}{
		{
			name:            "keyring with fallback",
			appName:         "My App",
			appID:           123456,
			patterns:        []string{"github.com/org/*"},
			priority:        5,
			backend:         secrets.StorageBackendKeyring,
			expandedKeyFile: "/path/to/key.pem",
		},
		{
			name:            "filesystem storage",
			appName:         "Test App",
			appID:           789012,
			patterns:        []string{"github.com/test/*", "github.com/org/*"},
			priority:        10,
			backend:         secrets.StorageBackendFilesystem,
			expandedKeyFile: "/home/user/.ssh/app.pem",
		},
		{
			name:            "keyring without fallback",
			appName:         "Secure App",
			appID:           111111,
			patterns:        []string{"github.com/secure/*"},
			priority:        1,
			backend:         secrets.StorageBackendKeyring,
			expandedKeyFile: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Just verify it doesn't panic
			identifier := fmt.Sprintf("%d", tt.appID)
			displaySetupSuccess(tt.appName, identifier, tt.patterns, tt.priority, tt.backend, tt.expandedKeyFile)
		})
	}
}

func TestSetupIssuer(t *testing.T) {
	tests := []struct {
		name     string
		appID    int64
		clientID string
		want     any
	}{
		{
			name:     "client id preferred",
			clientID: "Iv1.AbCdEfGhIjKlMn",
			want:     "Iv1.AbCdEfGhIjKlMn",
		},
		{
			name:  "app id fallback",
			appID: 123456,
			want:  int64(123456),
		},
		{
			name:     "both prefers client id",
			appID:    123456,
			clientID: "Iv1.Preferred",
			want:     "Iv1.Preferred",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := setupIssuer(tt.appID, tt.clientID)
			if got != tt.want {
				t.Errorf("setupIssuer() = %v (%T), want %v (%T)", got, got, tt.want, tt.want)
			}
		})
	}
}

func TestSetupRun_WithClientID(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config.yml")
	keyPath := filepath.Join(tempDir, "test-key.pem")

	testKey := generateTestRSAKey(t)
	if err := os.WriteFile(keyPath, []byte(testKey), 0600); err != nil {
		t.Fatalf("Failed to write test key: %v", err)
	}

	t.Setenv("GH_APP_AUTH_CONFIG", configPath)

	cmd := NewSetupCmd()
	cmd.Flags().Set("client-id", "Iv1.RunSetup")
	cmd.Flags().Set("key-file", keyPath)
	cmd.Flags().Set("patterns", "github.com/org/*")
	cmd.Flags().Set("installation-id", "789012")
	cmd.Flags().Set("use-filesystem", "true")

	err := cmd.Execute()
	if err != nil {
		t.Errorf("setupRun() with client ID error = %v", err)
	}
}

func TestSetupGitHubApp(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config.yml")
	keyPath := filepath.Join(tempDir, "test-key.pem")

	testKey := generateTestRSAKey(t)
	if err := os.WriteFile(keyPath, []byte(testKey), 0600); err != nil {
		t.Fatalf("Failed to write test key: %v", err)
	}

	t.Setenv("GH_APP_AUTH_CONFIG", configPath)

	t.Run("invalid pattern returns error without saving", func(t *testing.T) {
		invalidConfigPath := filepath.Join(t.TempDir(), "config.yml")
		t.Setenv("GH_APP_AUTH_CONFIG", invalidConfigPath)

		cfg := &config.Config{Version: "1.0"}
		app, err := setupGitHubApp(
			cfg, 4483281, "", keyPath, "Invalid Pattern App", 123456789,
			[]string{"github.com"}, 5, false, true, true,
		)
		if err == nil {
			t.Fatal("setupGitHubApp() returned nil error for invalid pattern")
		}
		if !strings.Contains(err.Error(), "invalid pattern") {
			t.Errorf("setupGitHubApp() error = %v, want invalid pattern error", err)
		}
		if app != nil {
			t.Fatal("setupGitHubApp() returned an app for invalid pattern")
		}
		if len(cfg.GitHubApps) != 0 {
			t.Fatalf("setupGitHubApp() modified config for invalid pattern: %+v", cfg.GitHubApps)
		}
		if _, statErr := os.Stat(invalidConfigPath); !os.IsNotExist(statErr) {
			t.Errorf("setupGitHubApp() created config for invalid pattern; stat error = %v", statErr)
		}
	})

	t.Run("env key with filesystem storage and no key file", func(t *testing.T) {
		t.Setenv("GH_APP_PRIVATE_KEY", testKey)

		cfg := &config.Config{Version: "1.0"}
		_, err := setupGitHubApp(
			cfg, 123456, "", "", "Env Filesystem App", 789012,
			[]string{"github.com/org/*"}, 5, false, true, true,
		)
		if err == nil || !strings.Contains(err.Error(), "filesystem storage requires --key-file") {
			t.Errorf("setupGitHubApp() error = %v, want filesystem storage requires --key-file", err)
		}
		if len(cfg.GitHubApps) != 0 {
			t.Errorf("setupGitHubApp() saved apps after a storage error: %+v", cfg.GitHubApps)
		}
	})

	t.Run("client id with provided installation id", func(t *testing.T) {
		cfg := &config.Config{Version: "1.0"}
		app, err := setupGitHubApp(
			cfg, 0, "Iv1.AbCdEfGhIjKlMn", keyPath, "Client ID App", 789012,
			[]string{"github.com/org/*"}, 5, false, true, false,
		)
		if err != nil {
			t.Fatalf("setupGitHubApp() error = %v", err)
		}
		if app == nil {
			t.Fatal("setupGitHubApp() returned nil app")
		}
		if app.ClientID != "Iv1.AbCdEfGhIjKlMn" {
			t.Errorf("ClientID = %q, want %q", app.ClientID, "Iv1.AbCdEfGhIjKlMn")
		}
		if app.InstallationID != 789012 {
			t.Errorf("InstallationID = %d, want %d", app.InstallationID, 789012)
		}
	})

	t.Run("client id with multiple orgs", func(t *testing.T) {
		cfg := &config.Config{Version: "1.0"}
		app, err := setupGitHubApp(
			cfg, 0, "Iv1.MultiOrg", keyPath, "Multi Org App", 789012,
			[]string{"github.com/org1/*", "github.com/org2/*"}, 5, false, true, false,
		)
		if err != nil {
			t.Fatalf("setupGitHubApp() error = %v", err)
		}
		if app == nil {
			t.Fatal("setupGitHubApp() returned nil app")
		}
		if app.ClientID != "Iv1.MultiOrg" {
			t.Errorf("ClientID = %q, want %q", app.ClientID, "Iv1.MultiOrg")
		}
	})
}

func TestSetupGitHubApp_KeyringUnavailable(t *testing.T) {
	keyring.MockInitWithError(errors.New("keyring unavailable"))
	defer keyring.MockInitWithError(nil)

	tempDir := t.TempDir()
	keyPath := filepath.Join(tempDir, "test-key.pem")
	testKey := generateTestRSAKey(t)
	if err := os.WriteFile(keyPath, []byte(testKey), 0600); err != nil {
		t.Fatalf("Failed to write test key: %v", err)
	}

	tests := []struct {
		name     string
		envKey   string
		keyFile  string
		patterns []string
	}{
		{"env key", testKey, "", []string{"github.com/org/*"}},
		{"key file", "", keyPath, []string{"github.com/org/*"}},
		{"env key with multiple orgs", testKey, "", []string{"github.com/org1/*", "github.com/org2/*"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Keep the secrets fallback directory out of the real home directory
			homeDir := t.TempDir()
			t.Setenv("HOME", homeDir)
			t.Setenv("USERPROFILE", homeDir)
			t.Setenv("GH_APP_AUTH_CONFIG", filepath.Join(t.TempDir(), "config.yml"))
			t.Setenv("GH_APP_PRIVATE_KEY", tt.envKey)

			// Run setup twice, as when the key is rotated or setup is repeated
			for run := 1; run <= 2; run++ {
				cfg := &config.Config{Version: "1.0"}
				app, err := setupGitHubApp(
					cfg, 123456, "", tt.keyFile, "Test App", 789012,
					tt.patterns, 5, true, false, true,
				)
				if err != nil {
					t.Fatalf("run %d: setupGitHubApp() error = %v", run, err)
				}
				if app.PrivateKeySource != config.PrivateKeySourceFilesystem {
					t.Errorf("run %d: PrivateKeySource = %v, want %v",
						run, app.PrivateKeySource, config.PrivateKeySourceFilesystem)
				}
			}

			saved, err := config.Load()
			if err != nil {
				t.Fatalf("config.Load() error = %v", err)
			}
			if len(saved.GitHubApps) == 0 {
				t.Fatal("no apps saved")
			}
			secretMgr := secrets.NewManager(filepath.Join(homeDir, ".config", "gh", "extensions", "gh-app-auth"))
			for _, app := range saved.GitHubApps {
				if err := app.Validate(); err != nil {
					t.Errorf("saved app %v: Validate() error = %v", app.Patterns, err)
				}
				key, err := app.GetPrivateKey(secretMgr)
				if err != nil {
					t.Fatalf("saved app %v: GetPrivateKey() error = %v", app.Patterns, err)
				}
				if key != testKey {
					t.Errorf("saved app %v: GetPrivateKey() returned a different key", app.Patterns)
				}
			}
		})
	}
}

func TestSetupGitHubApp_KeyringBecomesAvailable(t *testing.T) {
	keyring.MockInitWithError(errors.New("keyring unavailable"))
	defer keyring.MockInitWithError(nil)

	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv("GH_APP_AUTH_CONFIG", filepath.Join(t.TempDir(), "config.yml"))
	testKey := generateTestRSAKey(t)
	keyPath := filepath.Join(t.TempDir(), "test-key.pem")
	if err := os.WriteFile(keyPath, []byte(testKey), 0600); err != nil {
		t.Fatalf("Failed to write test key: %v", err)
	}

	setup := func(installationID int64, keyFile string, useFilesystem bool) {
		t.Helper()
		envKey := testKey
		if keyFile != "" {
			envKey = ""
		}
		t.Setenv("GH_APP_PRIVATE_KEY", envKey)
		cfg, err := config.LoadOrCreate()
		if err != nil {
			t.Fatalf("config.LoadOrCreate() error = %v", err)
		}
		if _, err := setupGitHubApp(
			cfg, 123456, "", keyFile, "Test App", installationID,
			[]string{"github.com/org/*"}, 5, !useFilesystem, useFilesystem, true,
		); err != nil {
			t.Fatalf("setupGitHubApp(installation %d) error = %v", installationID, err)
		}
	}

	// Two installations of one app saved while the keyring is unavailable
	// share the filesystem fallback file; a third uses the user's key file.
	setup(1, "", false)
	setup(2, "", false)
	setup(3, keyPath, true)

	// Setting up one installation again with a working keyring moves the key
	// to the keyring and removes the fallback file.
	keyring.MockInit()
	setup(1, "", false)

	saved, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load() error = %v", err)
	}
	if len(saved.GitHubApps) != 3 {
		t.Fatalf("saved %d apps, want 3", len(saved.GitHubApps))
	}
	secretMgr := secrets.NewManager(filepath.Join(homeDir, ".config", "gh", "extensions", "gh-app-auth"))
	for _, app := range saved.GitHubApps {
		key, err := app.GetPrivateKey(secretMgr)
		if err != nil {
			t.Errorf("installation %d: GetPrivateKey() error = %v", app.InstallationID, err)
			continue
		}
		if key != testKey {
			t.Errorf("installation %d: GetPrivateKey() returned a different key", app.InstallationID)
		}
		if app.InstallationID == 3 && app.PrivateKeyPath != keyPath {
			t.Errorf("installation 3: PrivateKeyPath = %q, want the user's key file %q", app.PrivateKeyPath, keyPath)
		}
	}
}

func TestSetupGitHubApp_KeyringBecomesUnavailable(t *testing.T) {
	keyring.MockInit()
	defer keyring.MockInitWithError(nil)

	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv("GH_APP_AUTH_CONFIG", filepath.Join(t.TempDir(), "config.yml"))
	oldKey := generateTestRSAKey(t)
	newKey := generateTestRSAKey(t)

	setup := func(installationID int64, key string) {
		t.Helper()
		t.Setenv("GH_APP_PRIVATE_KEY", key)
		cfg, err := config.LoadOrCreate()
		if err != nil {
			t.Fatalf("config.LoadOrCreate() error = %v", err)
		}
		if _, err := setupGitHubApp(
			cfg, 123456, "", "", "Test App", installationID,
			[]string{"github.com/org/*"}, 5, true, false, true,
		); err != nil {
			t.Fatalf("setupGitHubApp(installation %d) error = %v", installationID, err)
		}
	}

	// Installation 1 is saved with its key in the keyring. Later the keyring
	// is unavailable and installation 2 is set up with a new key, which goes
	// to the fallback file. Both entries share the app's key and must read
	// the new one.
	setup(1, oldKey)
	keyring.MockInitWithError(errors.New("keyring unavailable"))
	setup(2, newKey)

	saved, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load() error = %v", err)
	}
	if len(saved.GitHubApps) != 2 {
		t.Fatalf("saved %d apps, want 2", len(saved.GitHubApps))
	}

	// Read with a working keyring that still holds the old key, as when it
	// was only unavailable for a while.
	keyring.MockInit()
	if err := keyring.Set("gh-app-auth:Test App", "private_key", oldKey); err != nil {
		t.Fatalf("keyring.Set() error = %v", err)
	}
	secretMgr := secrets.NewManager(filepath.Join(homeDir, ".config", "gh", "extensions", "gh-app-auth"))
	for _, app := range saved.GitHubApps {
		key, err := app.GetPrivateKey(secretMgr)
		if err != nil {
			t.Errorf("installation %d: GetPrivateKey() error = %v", app.InstallationID, err)
			continue
		}
		if key != newKey {
			t.Errorf("installation %d: GetPrivateKey() returned the old key", app.InstallationID)
		}
	}
}

func TestSetupGitHubApp_ConfigSaveFailsAfterKeyringStore(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file permissions do not block writes on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	keyring.MockInitWithError(errors.New("keyring unavailable"))
	defer keyring.MockInitWithError(nil)

	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	configPath := filepath.Join(t.TempDir(), "config.yml")
	t.Setenv("GH_APP_AUTH_CONFIG", configPath)
	testKey := generateTestRSAKey(t)
	t.Setenv("GH_APP_PRIVATE_KEY", testKey)

	setup := func(installationID int64) error {
		cfg, err := config.LoadOrCreate()
		if err != nil {
			t.Fatalf("config.LoadOrCreate() error = %v", err)
		}
		_, err = setupGitHubApp(
			cfg, 123456, "", "", "Test App", installationID,
			[]string{"github.com/org/*"}, 5, true, false, true,
		)
		return err
	}

	// Two installations saved on the filesystem fallback file
	for _, id := range []int64{1, 2} {
		if err := setup(id); err != nil {
			t.Fatalf("setupGitHubApp(installation %d) error = %v", id, err)
		}
	}

	// The keyring store succeeds and removes the fallback file, but the
	// configuration that would point the entries at the keyring is not saved.
	keyring.MockInit()
	if err := os.Chmod(configPath, 0400); err != nil {
		t.Fatalf("Chmod() failed: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(configPath, 0600) })
	if err := setup(1); err == nil {
		t.Fatal("setupGitHubApp() succeeded with a read-only config file, want an error")
	}

	// The saved entries can still load the key
	saved, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load() error = %v", err)
	}
	secretMgr := secrets.NewManager(filepath.Join(homeDir, ".config", "gh", "extensions", "gh-app-auth"))
	for _, app := range saved.GitHubApps {
		key, err := app.GetPrivateKey(secretMgr)
		if err != nil {
			t.Errorf("installation %d: GetPrivateKey() error = %v", app.InstallationID, err)
			continue
		}
		if key != testKey {
			t.Errorf("installation %d: GetPrivateKey() returned a different key", app.InstallationID)
		}
	}
}
