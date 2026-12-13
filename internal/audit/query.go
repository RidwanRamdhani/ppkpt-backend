package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Filter adalah parameter daftar audit log yang sudah divalidasi.
type Filter struct {
	Username string
	Action   string
	Entity   string
	EntityID *int64
	From     *time.Time
	To       *time.Time
	Page     int
	PageSize int
}

// Entry adalah satu baris audit log yang aman ditampilkan ke admin.
type Entry struct {
	ID        int64           `json:"id"`
	UserID    *int64          `json:"user_id"`
	Username  string          `json:"username"`
	ActorType string          `json:"actor_type"`
	Action    string          `json:"action"`
	Entity    *string         `json:"entity"`
	EntityID  *int64          `json:"entity_id"`
	IPAddress *string         `json:"ip_address"`
	Detail    json.RawMessage `json:"detail,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

// Page adalah respons daftar audit log.
type Page struct {
	Items    []Entry `json:"items"`
	Total    int64   `json:"total"`
	Page     int     `json:"page"`
	PageSize int     `json:"page_size"`
}

// Reader membaca audit log. Tidak ada operasi tulis: tabel append-only.
type Reader struct {
	pool *pgxpool.Pool
}

// NewReader membuat Reader audit log.
func NewReader(pool *pgxpool.Pool) *Reader { return &Reader{pool: pool} }

// List mengembalikan audit log sesuai filter, terbaru lebih dahulu.
func (r *Reader) List(ctx context.Context, f Filter) (Page, error) {
	args := make([]any, 0, 8)
	where := []string{"TRUE"}

	add := func(condition string, value any) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(condition, len(args)))
	}

	if f.Username != "" {
		args = append(args, f.Username)
		n := len(args)
		where = append(where, fmt.Sprintf(
			"(lower(u.username) = lower($%d) OR lower(u.email) = lower($%d))", n, n))
	}
	if f.Action != "" {
		add("a.action = $%d", f.Action)
	}
	if f.Entity != "" {
		add("a.entity = $%d", f.Entity)
	}
	if f.EntityID != nil {
		add("a.entity_id = $%d", *f.EntityID)
	}
	if f.From != nil {
		add("a.created_at >= $%d", *f.From)
	}
	if f.To != nil {
		add("a.created_at < $%d", *f.To)
	}

	whereArgCount := len(args)
	args = append(args, f.PageSize)
	limit := len(args)
	args = append(args, (f.Page-1)*f.PageSize)
	offset := len(args)

	query := `
SELECT a.id, a.user_id, COALESCE(u.username, ''), a.actor_type, a.action,
       a.entity, a.entity_id, a.ip_address, a.detail, a.created_at,
       COUNT(*) OVER() AS total
FROM audit_logs a
LEFT JOIN users u ON u.id = a.user_id
WHERE ` + strings.Join(where, " AND ") + `
ORDER BY a.created_at DESC, a.id DESC
` + fmt.Sprintf("LIMIT $%d OFFSET $%d", limit, offset)

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return Page{}, fmt.Errorf("audit: daftar log: %w", err)
	}
	defer rows.Close()

	items := make([]Entry, 0, f.PageSize)
	var total int64
	for rows.Next() {
		var item Entry
		if err := rows.Scan(
			&item.ID,
			&item.UserID,
			&item.Username,
			&item.ActorType,
			&item.Action,
			&item.Entity,
			&item.EntityID,
			&item.IPAddress,
			&item.Detail,
			&item.CreatedAt,
			&total,
		); err != nil {
			return Page{}, fmt.Errorf("audit: baca log: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("audit: iterasi log: %w", err)
	}

	if total == 0 && f.Page > 1 {
		countQuery := `SELECT count(*) FROM audit_logs a LEFT JOIN users u ON u.id = a.user_id WHERE ` +
			strings.Join(where, " AND ")
		if err := r.pool.QueryRow(ctx, countQuery, args[:whereArgCount]...).Scan(&total); err != nil {
			return Page{}, fmt.Errorf("audit: hitung log: %w", err)
		}
	}

	return Page{Items: items, Total: total, Page: f.Page, PageSize: f.PageSize}, nil
}
