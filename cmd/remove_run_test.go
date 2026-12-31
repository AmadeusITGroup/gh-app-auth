package cmd

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmadeusITGroup/gh-app-auth/pkg/config"
	"github.com/AmadeusITGroup/gh-app-auth/pkg/secrets"
	"github.com/zalando/go-keyring"
	"gopkg.in/yaml.v3"
)

func TestRemoveRun_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	t.Run("remove with missing flags", func(t *testing.T) {
		cmd := NewRemoveCmd()

		err := cmd.Execute()
		if err == nil {
			t.Error("Expected error when no flags provided")
		}
	})

	t.Run("remove with conflicting flags", func(t *testing.T) {
		cmd := NewRemoveCmd()
		cmd.Flags().Set("app-id", "123456")
		cmd.Flags().Set("all", "true")

		err := cmd.Execute()
		if err == nil {
			t.Error("Expected error when both --app-id and --all provided")
		}
	})

	t.Run("remove with invalid app ID", func(t *testing.T) {
		cmd := NewRemoveCmd()
		cmd.Flags().Set("app-id", "0")

		err := cmd.Execute()
		if err == nil {
			t.Error("Expected error for invalid app ID")
		}
	})
}

func TestRemoveRun_NoConfig(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("GH_APP_AUTH_CONFIG", filepath.Join(tempDir, "nonexistent.yml"))

	t.Run("remove when no config exists", func(t *testing.T) {
		cmd := NewRemoveCmd()
		cmd.Flags().Set("app-id", "123456")
		cmd.Flags().Set("force", "true")

		err := cmd.Execute()
		// Should not error - just returns message
		if err != nil {
			t.Logf("Command returned: %v (may be expected)", err)
		}
	})
}

func TestRemoveRun_EmptyConfig(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config.yml")

	// Create empty config
	cfg := &config.Config{
		Version:    "1.0",
		GitHubApps: []config.GitHubApp{},
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("Failed to marshal config: %v", err)
	}
	if err := os.WriteFile(configPath, data, 0600); err != nil {
		t.Fatalf("Failed to write config: %v", err)
	}

	t.Setenv("GH_APP_AUTH_CONFIG", configPath)

	t.Run("remove when no apps configured", func(t *testing.T) {
		cmd := NewRemoveCmd()
		cmd.Flags().Set("app-id", "123456")
		cmd.Flags().Set("force", "true")

		err := cmd.Execute()
		// Should not error - just returns message
		if err != nil {
			t.Logf("Command returned: %v (may be expected)", err)
		}
	})
}

func TestRemoveRun_RemoveSingleApp(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config.yml")
	keyPath := filepath.Join(tempDir, "test-key.pem")

	// Generate valid test key
	testKey := generateTestRSAKey(t)
	if err := os.WriteFile(keyPath, []byte(testKey), 0600); err != nil {
		t.Fatalf("Failed to write test key: %v", err)
	}

	// Create test config with multiple apps
	cfg := &config.Config{
		Version: "1.0",
		GitHubApps: []config.GitHubApp{
			{
				Name:             "Test App 1",
				AppID:            123456,
				InstallationID:   789012,
				Patterns:         []string{"github.com/org1/*"},
				Priority:         10,
				PrivateKeySource: config.PrivateKeySourceFilesystem,
				PrivateKeyPath:   keyPath,
			},
			{
				Name:             "Test App 2",
				AppID:            234567,
				InstallationID:   890123,
				Patterns:         []string{"github.com/org2/*"},
				Priority:         5,
				PrivateKeySource: config.PrivateKeySourceKeyring,
			},
		},
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("Failed to marshal config: %v", err)
	}
	if err := os.WriteFile(configPath, data, 0600); err != nil {
		t.Fatalf("Failed to write config: %v", err)
	}

	t.Setenv("GH_APP_AUTH_CONFIG", configPath)

	t.Run("remove single app with force", func(t *testing.T) {
		cmd := NewRemoveCmd()
		cmd.Flags().Set("app-id", "123456")
		cmd.Flags().Set("force", "true")

		err := cmd.Execute()
		if err != nil {
			t.Errorf("Remove command failed: %v", err)
		}

		// Verify app was removed
		updatedCfg, err := config.Load()
		if err != nil {
			t.Fatalf("Failed to load updated config: %v", err)
		}

		if len(updatedCfg.GitHubApps) != 1 {
			t.Errorf("Expected 1 app remaining, got %d", len(updatedCfg.GitHubApps))
		}

		if len(updatedCfg.GitHubApps) > 0 && updatedCfg.GitHubApps[0].AppID == 123456 {
			t.Error("App 123456 should have been removed")
		}
	})

	t.Run("remove non-existent app", func(t *testing.T) {
		cmd := NewRemoveCmd()
		cmd.Flags().Set("app-id", "999999")
		cmd.Flags().Set("force", "true")

		err := cmd.Execute()
		if err == nil {
			t.Error("Expected error when removing non-existent app")
		}
	})
}

func TestRemoveRun_RemoveAllApps(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config.yml")
	keyPath := filepath.Join(tempDir, "test-key.pem")

	// Generate valid test key
	testKey := generateTestRSAKey(t)
	if err := os.WriteFile(keyPath, []byte(testKey), 0600); err != nil {
		t.Fatalf("Failed to write test key: %v", err)
	}

	// Create test config with multiple apps
	cfg := &config.Config{
		Version: "1.0",
		GitHubApps: []config.GitHubApp{
			{
				Name:             "Test App 1",
				AppID:            123456,
				InstallationID:   789012,
				Patterns:         []string{"github.com/org1/*"},
				Priority:         10,
				PrivateKeySource: config.PrivateKeySourceFilesystem,
				PrivateKeyPath:   keyPath,
			},
			{
				Name:             "Test App 2",
				AppID:            234567,
				InstallationID:   890123,
				Patterns:         []string{"github.com/org2/*"},
				Priority:         5,
				PrivateKeySource: config.PrivateKeySourceKeyring,
			},
		},
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("Failed to marshal config: %v", err)
	}
	if err := os.WriteFile(configPath, data, 0600); err != nil {
		t.Fatalf("Failed to write config: %v", err)
	}

	t.Setenv("GH_APP_AUTH_CONFIG", configPath)

	t.Run("remove all apps with force", func(t *testing.T) {
		cmd := NewRemoveCmd()
		cmd.Flags().Set("all", "true")
		cmd.Flags().Set("force", "true")

		err := cmd.Execute()
		if err != nil {
			t.Errorf("Remove command failed: %v", err)
		}

		// Verify all apps were removed
		// Note: config.Load() will fail validation because it requires at least one app
		// So we check that the config file was modified or removed
		updatedCfg, err := config.Load()
		if err != nil {
			// This is expected - config requires at least one app
			t.Logf("Config load failed as expected (empty config): %v", err)
			return
		}

		// If Load succeeded somehow, verify apps are empty
		if len(updatedCfg.GitHubApps) != 0 {
			t.Errorf("Expected 0 apps remaining, got %d", len(updatedCfg.GitHubApps))
		}
	})
}

func TestRemoveRun_RemoveByClientID(t *testing.T) {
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

	cfg := &config.Config{
		Version: "1.0",
		GitHubApps: []config.GitHubApp{
			{
				Name:             "Client ID App",
				ClientID:         "Iv1.ClientApp123",
				InstallationID:   789012,
				Patterns:         []string{"github.com/client-org/*"},
				Priority:         10,
				PrivateKeySource: config.PrivateKeySourceFilesystem,
				PrivateKeyPath:   keyPath,
			},
			{
				Name:             "Numeric App",
				AppID:            123456,
				InstallationID:   890123,
				Patterns:         []string{"github.com/org/*"},
				Priority:         5,
				PrivateKeySource: config.PrivateKeySourceFilesystem,
				PrivateKeyPath:   keyPath,
			},
		},
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("Failed to marshal config: %v", err)
	}
	if err := os.WriteFile(configPath, data, 0600); err != nil {
		t.Fatalf("Failed to write config: %v", err)
	}

	t.Setenv("GH_APP_AUTH_CONFIG", configPath)

	t.Run("remove by client id with force", func(t *testing.T) {
		cmd := NewRemoveCmd()
		cmd.Flags().Set("client-id", "Iv1.ClientApp123")
		cmd.Flags().Set("force", "true")

		err := cmd.Execute()
		if err != nil {
			t.Errorf("Remove command failed: %v", err)
		}

		updatedCfg, err := config.Load()
		if err != nil {
			t.Fatalf("Failed to load updated config: %v", err)
		}

		if len(updatedCfg.GitHubApps) != 1 {
			t.Errorf("Expected 1 app remaining, got %d", len(updatedCfg.GitHubApps))
		}

		if len(updatedCfg.GitHubApps) > 0 && updatedCfg.GitHubApps[0].ClientID != "" {
			t.Error("Client ID app should have been removed")
		}
	})
}

func TestRemoveRun_ConflictingFlagsWithClientID(t *testing.T) {
	cmd := NewRemoveCmd()
	cmd.Flags().Set("client-id", "Iv1.Conflict")
	cmd.Flags().Set("all", "true")

	err := cmd.Execute()
	if err == nil {
		t.Error("Expected error for conflicting flags")
	}
}

func TestRemoveSingleApp_SharedKey(t *testing.T) {
	keyring.MockInit()
	defer keyring.MockInitWithError(nil)

	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv("GH_APP_AUTH_CONFIG", filepath.Join(homeDir, "config.yml"))

	// One app set up for two organizations: two installations, one stored key
	cfg := &config.Config{
		Version: "1.0",
		GitHubApps: []config.GitHubApp{
			{
				Name:             "Shared App",
				ClientID:         "Iv1.Shared",
				InstallationID:   111,
				Patterns:         []string{"github.com/org-a/"},
				PrivateKeySource: config.PrivateKeySourceKeyring,
			},
			{
				Name:             "Shared App",
				ClientID:         "Iv1.Shared",
				InstallationID:   222,
				Patterns:         []string{"github.com/org-b/"},
				PrivateKeySource: config.PrivateKeySourceKeyring,
			},
		},
	}
	secretMgr := secrets.NewManager(filepath.Join(homeDir, ".config", "gh", "extensions", "gh-app-auth"))
	if _, err := cfg.GitHubApps[0].SetPrivateKey(secretMgr, "test-key"); err != nil {
		t.Fatalf("Failed to store key: %v", err)
	}

	if err := removeSingleApp(cfg, 0, "Iv1.Shared", true); err != nil {
		t.Fatalf("Failed to remove the first installation: %v", err)
	}
	if len(cfg.GitHubApps) != 1 || cfg.GitHubApps[0].InstallationID != 222 {
		t.Fatalf("Expected only installation 222 to remain, got %+v", cfg.GitHubApps)
	}
	last := cfg.GitHubApps[0]
	if key, err := last.GetPrivateKey(secretMgr); err != nil || key != "test-key" {
		t.Errorf("Remaining installation lost its key: got %q, error %v", key, err)
	}

	if err := removeSingleApp(cfg, 0, "Iv1.Shared", true); err != nil {
		t.Fatalf("Failed to remove the last installation: %v", err)
	}
	if last.HasPrivateKey(secretMgr) {
		t.Error("Key should be deleted with the last installation")
	}
}

func TestRemoveSingleApp_SameNameKeyFile(t *testing.T) {
	const fallbackDir = ".config/gh/extensions/gh-app-auth"
	const fallbackFile = fallbackDir + "/secrets/Shared App.private_key"

	tests := []struct {
		name     string
		keyFile  string // key file of the entry that stays, below the home directory
		tilde    bool   // the config names it with ~
		gone     bool   // the file no longer exists
		noSource bool   // the config has no private_key_source
		wantKept bool
		wantKey  string // key the entry that stays reads afterwards
	}{
		{name: "own key file", keyFile: "own.pem", wantKey: "file-key"},
		{name: "fallback file", keyFile: fallbackFile, wantKept: true, wantKey: "file-key"},
		{name: "fallback file with tilde", keyFile: fallbackFile, tilde: true, wantKept: true, wantKey: "file-key"},
		{name: "fallback file gone", keyFile: fallbackFile, gone: true, wantKept: true, wantKey: "stored-key"},
		{
			name: "fallback file gone, with tilde", keyFile: fallbackFile, tilde: true, gone: true,
			wantKept: true, wantKey: "stored-key",
		},
		{name: "fallback file without source", keyFile: fallbackFile, noSource: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			keyring.MockInit()
			defer keyring.MockInitWithError(nil)

			homeDir := t.TempDir()
			t.Setenv("HOME", homeDir)
			t.Setenv("USERPROFILE", homeDir)
			t.Setenv("GH_APP_AUTH_CONFIG", filepath.Join(homeDir, "config.yml"))

			keyFile := filepath.Join(homeDir, tt.keyFile)
			keyPath := keyFile
			if tt.tilde {
				keyPath = "~/" + tt.keyFile
			}
			cfg := &config.Config{
				Version: "1.0",
				GitHubApps: []config.GitHubApp{
					{
						Name:             "Shared App",
						ClientID:         "Iv1.Shared",
						InstallationID:   111,
						Patterns:         []string{"github.com/org-a/"},
						PrivateKeySource: config.PrivateKeySourceKeyring,
					},
					{
						Name:             "Shared App",
						ClientID:         "Iv1.Shared",
						InstallationID:   222,
						Patterns:         []string{"github.com/org-b/"},
						PrivateKeySource: config.PrivateKeySourceFilesystem,
						PrivateKeyPath:   keyPath,
					},
				},
			}
			secretMgr := secrets.NewManager(filepath.Join(homeDir, fallbackDir))
			if _, err := cfg.GitHubApps[0].SetPrivateKey(secretMgr, "stored-key"); err != nil {
				t.Fatalf("Failed to store key: %v", err)
			}
			if err := os.MkdirAll(filepath.Dir(keyFile), 0700); err != nil {
				t.Fatalf("Failed to create key directory: %v", err)
			}
			if !tt.gone {
				if err := os.WriteFile(keyFile, []byte("file-key"), 0600); err != nil {
					t.Fatalf("Failed to write key file: %v", err)
				}
			}
			if tt.noSource {
				cfg.GitHubApps[1].PrivateKeySource = ""
			}

			r, w, err := os.Pipe()
			if err != nil {
				t.Fatalf("Failed to create pipe: %v", err)
			}
			oldStdout := os.Stdout
			os.Stdout = w
			err = removeSingleApp(cfg, 0, "Iv1.Shared", true)
			os.Stdout = oldStdout
			w.Close()
			output, _ := io.ReadAll(r)
			if err != nil {
				t.Fatalf("Failed to remove the keyring entry: %v", err)
			}

			_, _, err = secretMgr.Get("Shared App", secrets.SecretTypePrivateKey)
			if kept := err == nil; kept != tt.wantKept {
				t.Errorf("Stored key kept = %v, want %v", kept, tt.wantKept)
			}
			if kept := strings.Contains(string(output), "Private key kept"); kept != tt.wantKept {
				t.Errorf("Kept message shown = %v, want %v, output:\n%s", kept, tt.wantKept, output)
			}
			if key, err := cfg.GitHubApps[0].GetPrivateKey(secretMgr); key != tt.wantKey {
				t.Errorf("Remaining entry reads key %q, want %q, error %v", key, tt.wantKey, err)
			}
		})
	}
}
