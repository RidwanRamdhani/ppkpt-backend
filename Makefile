-include .env
export

# Perintah Go dapat dioverride: make test GO="C:/Go/bin/go.exe"
GO ?= go

# Jumlah kasus dummy untuk make seed-cases.
N ?= 10000

# GNU Make di Windows tidak selalu menemukan sh.exe meski Git/MSYS terpasang,
# sehingga resep POSIX bisa gagal tanpa pesan. Pilih sh yang tersedia.
ifeq ($(OS),Windows_NT)
  SH_CANDIDATES := C:/msys64/usr/bin/sh.exe C:/Program Files/Git/usr/bin/sh.exe C:/Program Files/Git/bin/sh.exe
  SH_FOUND := $(firstword $(wildcard $(SH_CANDIDATES)))
  ifneq ($(SH_FOUND),)
    SHELL := $(SH_FOUND)
  endif
endif

.PHONY: up up-av migrate-up migrate-down run provision seed seed-demo seed-cases test test-integration test-e2e postman-env postman-run lint vuln security

up:
	docker compose -f deploy/docker-compose.yml --env-file .env up -d db silo mailpit

# Termasuk clamd (profil "av") untuk pemindaian antivirus unggahan bukti.
up-av:
	docker compose -f deploy/docker-compose.yml --env-file .env --profile av up -d db silo mailpit clamav

migrate-up:
	migrate -path migrations -database "$(MIGRATE_URL)" up

migrate-down:
	migrate -path migrations -database "$(MIGRATE_URL)" down

run:
	$(GO) run ./cmd/api

# Kelola akun petugas/pejabat, mis.: make provision ARGS="list"
#   make provision ARGS='create -name "Satgas A" -username satgas.a -email a@kampus.ac.id -role SATGAS'
provision:
	$(GO) run ./cmd/provision $(ARGS)

# Akun awal dari SEED_* di .env (aman dijalankan ulang).
seed:
	$(GO) run ./cmd/seed

# Tambah akun demo (Satgas A/B/C, Pejabat A, Admin A). Ditolak bila APP_ENV
# production. Password: SEED_DEMO_PASSWORD, atau dibuat acak (tampil sekali).
seed-demo:
	$(GO) run ./cmd/seed -demo

# Isi kasus dummy dashboard (default 10.000). Contoh: make seed-cases N=1000
# Hapus dulu data dummy lama: make seed-cases ARGS=-reset-cases
seed-cases:
	$(GO) run ./cmd/seed -cases $(N) $(ARGS)

test:
	$(GO) test ./... -race -cover -count=1

# Memerlukan database yang sudah dimigrasi dan .env berisi DATABASE_URL.
# -p 1 menjalankan paket satu per satu: tes integrasi berbagi satu database,
# sehingga paket paralel dapat saling mengganggu hitungan global.
test-integration:
	TEST_DATABASE_URL="$(DATABASE_URL)" $(GO) test -p 1 ./cmd/api ./internal/analysis ./internal/audit ./internal/auth ./internal/cases ./internal/dashboard ./internal/deadline ./internal/decision ./internal/master ./internal/referral ./internal/report ./internal/review ./internal/scenario ./internal/workflow -count=1

# Uji end-to-end modul autentikasi terhadap API sungguhan (curl). Butuh database
# yang sudah dimigrasi; API dijalankan otomatis bila belum berjalan.
test-e2e:
	bash scripts/test-auth.sh

# Postman: buat akun uji + environment, lalu (opsional) jalankan lewat Newman.
# API harus berjalan dengan RATE_LIMIT_AUTH_PER_MINUTE=1000.
postman-env:
	bash scripts/prepare-postman.sh

postman-run: postman-env
	newman run postman/ppkpt-auth.postman_collection.json -e postman/ppkpt-local.generated.postman_environment.json

lint:
	golangci-lint run ./...

# govulncheck source mode (v1.11.0) belum bisa memuat stdlib Go 1.27
# (gagal type-check generic method di math/rand/v2), jadi pindai binary hasil
# build dengan -mode=binary: tetap mencakup stdlib + modul yang tertaut.
ifeq ($(OS),Windows_NT)
RM_FILE := cmd /c del /f /q
else
RM_FILE := rm -f
endif

vuln:
	$(GO) build -o api-vulncheck.exe ./cmd/api
	govulncheck -mode=binary api-vulncheck.exe
	$(RM_FILE) api-vulncheck.exe

# Gerbang keamanan Phase 12 (NFR-11): lint termasuk gosec + pemindaian CVE.
security: lint vuln