package config

import (
	"encoding/base64"
	"testing"
)

func setRequiredEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_URL", "postgres://contoh")
	t.Setenv("S3_ENDPOINT", "localhost:9000")
	t.Setenv("S3_BUCKET", "ppkpt-evidence")
}

func TestLoad_MFA(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("APP_ENV", "dev")
	t.Setenv("MFA_ENABLED", "")
	t.Setenv("MFA_ENCRYPTION_KEY", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("dev tanpa MFA: %v", err)
	}
	if cfg.MFA.Enabled {
		t.Fatal("MFA harus nonaktif secara default di dev")
	}

	t.Setenv("MFA_ENABLED", "true")
	if _, err := Load(); err == nil {
		t.Fatal("MFA_ENABLED=true tanpa kunci harus ditolak")
	}

	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	t.Setenv("MFA_ENCRYPTION_KEY", key)
	cfg, err = Load()
	if err != nil {
		t.Fatalf("dengan kunci: %v", err)
	}
	if !cfg.MFA.Enabled || len(cfg.MFA.EncryptionKey) != 32 {
		t.Fatalf("MFA = %+v", cfg.MFA)
	}

	t.Setenv("MFA_ENCRYPTION_KEY", "pendek")
	if _, err := Load(); err == nil {
		t.Fatal("kunci bukan 32 byte harus ditolak")
	}
}

func TestLoad_MFAProduksiAktifSecaraDefault(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("APP_ENV", "production")
	t.Setenv("MFA_ENABLED", "")
	t.Setenv("MFA_ENCRYPTION_KEY", "")
	if _, err := Load(); err == nil {
		t.Fatal("produksi tanpa MFA_ENCRYPTION_KEY harus gagal saat start")
	}

	t.Setenv("MFA_ENABLED", "false")
	if _, err := Load(); err == nil {
		t.Fatal("produksi dengan MFA_ENABLED=false harus ditolak")
	}
}

func TestLoad_MemakaiDefaultRateLimitDanFallbackStorageDev(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://contoh")
	t.Setenv("S3_ENDPOINT", "localhost:9000")
	t.Setenv("S3_BUCKET", "ppkpt-evidence")
	t.Setenv("S3_ACCESS_KEY", "")
	t.Setenv("S3_SECRET_KEY", "")
	t.Setenv("MINIO_ROOT_USER", "root-dev")
	t.Setenv("MINIO_ROOT_PASSWORD", "rahasia-dev")
	t.Setenv("RATE_LIMIT_PUBLIC_PER_MINUTE", "")
	t.Setenv("RATE_LIMIT_AUTH_PER_MINUTE", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.RateLimit.PublicPerMinute != 10 {
		t.Errorf("PublicPerMinute = %d, mau 10", cfg.RateLimit.PublicPerMinute)
	}
	if cfg.RateLimit.AuthPerMinute != 5 {
		t.Errorf("AuthPerMinute = %d, mau 5", cfg.RateLimit.AuthPerMinute)
	}
	if cfg.Storage.AccessKey != "root-dev" || cfg.Storage.SecretKey != "rahasia-dev" {
		t.Errorf("fallback kredensial dev tidak dipakai: access=%q secret=%q",
			cfg.Storage.AccessKey, cfg.Storage.SecretKey)
	}
}

func TestLoad_MembacaClamAVAddr(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("CLAMAV_ADDR", "  localhost:3310  ")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ClamAVAddr != "localhost:3310" {
		t.Errorf("ClamAVAddr = %q, mau %q", cfg.ClamAVAddr, "localhost:3310")
	}
}

func TestLoad_MenolakDatabaseURLKosong(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("S3_ENDPOINT", "localhost:9000")

	if _, err := Load(); err == nil {
		t.Fatal("DATABASE_URL kosong harus ditolak")
	}
}

func TestLoad_MenolakEndpointStorageKosong(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://contoh")
	t.Setenv("S3_ENDPOINT", "")

	if _, err := Load(); err == nil {
		t.Fatal("S3_ENDPOINT kosong harus ditolak")
	}
}

func TestIsProductionEnv(t *testing.T) {
	for env, want := range map[string]bool{
		"production": true, " Production ": true, "PROD": true, "prod ": true, "\nprod": true,
		"dev": false, "staging": false, "": false, "production-api": false, "productive": false,
	} {
		if got := IsProductionEnv(env); got != want {
			t.Errorf("IsProductionEnv(%q) = %v, mau %v", env, got, want)
		}
	}
}

// setProdEnv menyiapkan konfigurasi produksi yang sudah aman; subtest cukup
// mengubah satu variabel untuk memastikan validasi menolaknya.
func setProdEnv(t *testing.T) {
	t.Helper()
	setRequiredEnv(t)
	t.Setenv("APP_ENV", "production")
	t.Setenv("MFA_ENABLED", "true")
	t.Setenv("MFA_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("DATABASE_URL", "postgres://ppkpt_app:app@db:5432/ppkpt?sslmode=require")
	t.Setenv("COOKIE_SECURE", "true")
	t.Setenv("S3_USE_SSL", "true")
}

func TestLoad_ProduksiKonfigurasiAmanLolos(t *testing.T) {
	setProdEnv(t)
	if _, err := Load(); err != nil {
		t.Fatalf("konfigurasi produksi yang aman harus lolos: %v", err)
	}
}

func TestLoad_ProduksiMenolakKonfigurasiLemah(t *testing.T) {
	for name, mutate := range map[string]func(t *testing.T){
		"COOKIE_SECURE=false": func(t *testing.T) { t.Setenv("COOKIE_SECURE", "false") },
		"COOKIE_SECURE kosong": func(t *testing.T) { t.Setenv("COOKIE_SECURE", "") },
		"S3_USE_SSL=false":    func(t *testing.T) { t.Setenv("S3_USE_SSL", "false") },
		"sslmode=disable di DATABASE_URL": func(t *testing.T) {
			t.Setenv("DATABASE_URL", "postgres://ppkpt_app:app@db:5432/ppkpt?sslmode=disable")
		},
		"SSLMODE=DISABLE (huruf besar) di DATABASE_URL": func(t *testing.T) {
			t.Setenv("DATABASE_URL", "postgres://ppkpt_app:app@db:5432/ppkpt?SSLMode=Disable")
		},
	} {
		t.Run(name, func(t *testing.T) {
			setProdEnv(t)
			mutate(t)
			if _, err := Load(); err == nil {
				t.Fatal("konfigurasi produksi yang lemah harus ditolak saat start")
			}
		})
	}
}

func TestLoad_DevMasihMengizinkanKonfigurasiLonggar(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("APP_ENV", "dev")
	t.Setenv("MFA_ENABLED", "false")
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("S3_USE_SSL", "false")
	t.Setenv("DATABASE_URL", "postgres://ppkpt_app:app@localhost:5432/ppkpt?sslmode=disable")
	if _, err := Load(); err != nil {
		t.Fatalf("dev boleh memakai konfigurasi longgar: %v", err)
	}
}

func TestLoad_DefaultHTTPAddrLoopback(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("HTTP_ADDR", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != "127.0.0.1:8080" {
		t.Errorf("HTTPAddr default = %q, mau loopback 127.0.0.1:8080", cfg.HTTPAddr)
	}
}
