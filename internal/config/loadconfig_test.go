package config

import (
	"os"
	"path/filepath"
	"testing"
)

// 环境变量必须能覆盖配置文件，包括 .env 里沿用的短键名 UPLOAD_DIR / BASE_URL。
func TestLoadLocalDev_EnvOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	body := "server:\n  port: 8081\njwt:\n  secret: \"\"\ndatabase:\n  host: localhost\n  port: 3307\n  user: root\n  password: \"from-file\"\n  dbname: feedsystem\nredis:\n  host: localhost\n  port: 6379\nrabbitmq:\n  host: localhost\n  port: 5672\n  username: admin\nstorage:\n  upload_dir: ./uploads\n  base_url: http://localhost:8081/uploads\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	t.Run("values come from the file when no env is set", func(t *testing.T) {
		cfg, usedDefault, err := LoadLocalDev(path)
		if err != nil {
			t.Fatalf("LoadLocalDev() err = %v", err)
		}
		if usedDefault {
			t.Fatal("usedDefault = true, want false")
		}
		if cfg.Storage.UploadDir != "./uploads" || cfg.Database.Password != "from-file" {
			t.Fatalf("unexpected cfg: upload_dir=%q db password=%q", cfg.Storage.UploadDir, cfg.Database.Password)
		}
	})

	t.Run("standard and legacy env names both apply", func(t *testing.T) {
		t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")
		t.Setenv("UPLOAD_DIR", "/data/legacy")
		t.Setenv("STORAGE_BASE_URL", "https://cdn.example.com/uploads")

		cfg, _, err := LoadLocalDev(path)
		if err != nil {
			t.Fatalf("LoadLocalDev() err = %v", err)
		}
		if cfg.JWT.Secret != "0123456789abcdef0123456789abcdef" {
			t.Errorf("JWT.Secret = %q, want value from JWT_SECRET", cfg.JWT.Secret)
		}
		if cfg.Storage.UploadDir != "/data/legacy" {
			t.Errorf("Storage.UploadDir = %q, want value from legacy UPLOAD_DIR", cfg.Storage.UploadDir)
		}
		if cfg.Storage.BaseURL != "https://cdn.example.com/uploads" {
			t.Errorf("Storage.BaseURL = %q, want value from STORAGE_BASE_URL", cfg.Storage.BaseURL)
		}
	})
}

// 配置文件不存在时返回内置默认值，调用方据此决定是告警还是拒绝启动。
func TestLoadLocalDev_MissingFileUsesDefaults(t *testing.T) {
	cfg, usedDefault, err := LoadLocalDev(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("LoadLocalDev() err = %v", err)
	}
	if !usedDefault {
		t.Fatal("usedDefault = false, want true")
	}
	if cfg.Server.Port != DefaultLocalConfig().Server.Port {
		t.Fatalf("Server.Port = %d, want default %d", cfg.Server.Port, DefaultLocalConfig().Server.Port)
	}
}
