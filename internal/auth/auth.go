// Package auth mengimplementasikan Modul Authentication and Account (M03):
// login petugas, sesi berbasis cookie, otorisasi role di server, ganti
// password, dan pembuatan/penonaktifan akun oleh sistem (tanpa halaman UI).
//
// Prinsip utama:
//   - Password disimpan sebagai hash bcrypt (NFR-05); token sesi tidak pernah
//     disimpan mentah, hanya hash SHA-256-nya (kolom sessions.id).
//   - Cookie sesi HttpOnly, Secure (sesuai konfigurasi), dan SameSite=Lax (NFR-14).
//   - Sesi berakhir karena tidak aktif (SESSION_IDLE_MINUTES) atau karena batas
//     mutlak (SESSION_ABSOLUTE_HOURS).
//   - Akun dikunci sementara setelah LOGIN_MAX_ATTEMPTS percobaan gagal (FR-21).
//   - Otorisasi selalu diterapkan di server, bukan hanya di antarmuka (NFR-10).
package auth

import (
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/config"
)

// Role pengguna petugas. Pelapor tidak memiliki akun.
//
// RoleAdmin adalah role baru Fase 1 revisi (#8): pengelola penugasan kasus,
// approver BAP (#14), dan pengelola konfigurasi tenggat (#16) serta pembaca
// audit log (#9). Admin tidak menggantikan Satgas/Pejabat dalam alur kasus.
const (
	RoleSatgas  = "SATGAS"
	RolePejabat = "PEJABAT"
	RoleAdmin   = "ADMIN"
)

// IsValidRole melaporkan apakah role dikenal sistem.
func IsValidRole(role string) bool {
	return role == RoleSatgas || role == RolePejabat || role == RoleAdmin
}

const (
	// SessionCookieName adalah nama cookie sesi.
	SessionCookieName = "ppkpt_session"

	// MFACookieName adalah cookie status setengah-jadi antara password valid
	// dan 2FA selesai. Cookie ini bukan sesi dan tidak diterima middleware.
	MFACookieName = "ppkpt_mfa"

	// CodePasswordChangeRequired adalah kode mesin untuk akun yang wajib
	// mengganti password sebelum memakai endpoint lain (FR-20).
	CodePasswordChangeRequired = "PASSWORD_CHANGE_REQUIRED" //nolint:gosec // kode galat, bukan kredensial
)

// Options adalah konfigurasi perilaku autentikasi.
type Options struct {
	BcryptCost        int
	LoginMaxAttempts  int
	LoginLockDuration time.Duration
	SessionIdle       time.Duration
	SessionAbsolute   time.Duration
	CookieSecure      bool

	// 2FA TOTP (FR-17 revisi). MFAEnabled sengaja default false pada struct
	// kosong agar pengujian unit bisa memakai jalur login lama; konfigurasi
	// aplikasi mengaktifkannya secara eksplisit lewat OptionsFromConfig.
	MFAEnabled       bool
	MFAIssuer        string
	MFAChallengeTTL  time.Duration
	MFAMaxAttempts   int
	MFARecoveryCodes int
	MFAEncryptionKey []byte
}

// OptionsFromConfig menurunkan Options dari konfigurasi aplikasi.
func OptionsFromConfig(cfg config.Config) Options {
	return Options{
		BcryptCost:        cfg.BcryptCost,
		LoginMaxAttempts:  cfg.LoginMaxAttempts,
		LoginLockDuration: time.Duration(cfg.LoginLockMinutes) * time.Minute,
		SessionIdle:       time.Duration(cfg.SessionIdleMinutes) * time.Minute,
		SessionAbsolute:   time.Duration(cfg.SessionAbsoluteHours) * time.Hour,
		CookieSecure:      cfg.CookieSecure,
		MFAEnabled:        cfg.MFA.Enabled,
		MFAIssuer:         cfg.MFA.Issuer,
		MFAChallengeTTL:   time.Duration(cfg.MFA.ChallengeTTL) * time.Minute,
		MFAMaxAttempts:    cfg.MFA.MaxAttempts,
		MFARecoveryCodes:  cfg.MFA.RecoveryCodes,
		MFAEncryptionKey:  cfg.MFA.EncryptionKey,
	}
}

// withDefaults mengganti nilai yang tidak masuk akal dengan default aman.
func (o Options) withDefaults() Options {
	if o.BcryptCost <= 0 {
		o.BcryptCost = 12
	}
	if o.LoginMaxAttempts <= 0 {
		o.LoginMaxAttempts = 5
	}
	if o.LoginLockDuration <= 0 {
		o.LoginLockDuration = 15 * time.Minute
	}
	if o.SessionIdle <= 0 {
		o.SessionIdle = 30 * time.Minute
	}
	if o.SessionAbsolute <= 0 {
		o.SessionAbsolute = 8 * time.Hour
	}
	if o.MFAIssuer == "" {
		o.MFAIssuer = "PPKPT"
	}
	if o.MFAChallengeTTL <= 0 {
		o.MFAChallengeTTL = 5 * time.Minute
	}
	if o.MFAMaxAttempts <= 0 {
		o.MFAMaxAttempts = 5
	}
	if o.MFARecoveryCodes <= 0 {
		o.MFARecoveryCodes = 10
	}
	return o
}

// User adalah akun petugas/pejabat tanpa data rahasia. Hash password tidak
// pernah menjadi bagian dari tipe ini.
type User struct {
	ID                 int64      `json:"id"`
	Name               string     `json:"name"`
	Username           string     `json:"username"`
	Email              string     `json:"email"`
	Role               string     `json:"role"`
	IsActive           bool       `json:"is_active"`
	MustChangePassword bool       `json:"must_change_password"`
	TotpEnabled        bool       `json:"totp_enabled"`
	LastLoginAt        *time.Time `json:"last_login_at,omitempty"`
	CreatedAt          time.Time  `json:"-"`
}

// Principal adalah identitas yang sudah terautentikasi pada satu request.
type Principal struct {
	UserID             int64
	Name               string
	Username           string
	Email              string
	Role               string
	MustChangePassword bool
	TotpEnabled        bool
	// SessionID adalah hash token sesi (kunci baris sessions), bukan token mentah.
	SessionID string
}
