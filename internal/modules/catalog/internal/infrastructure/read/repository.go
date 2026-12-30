package read

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/ports"
	"review-api/internal/modules/catalog/internal/infrastructure"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) Get(ctx context.Context, key contract.Key) (ports.MediaObject, error) {
	if r == nil || r.pool == nil || key.ID == uuid.Nil {
		return ports.MediaObject{}, contract.ErrNotFound
	}
	table, ok := infrastructure.Table(key.Type)
	if !ok {
		return ports.MediaObject{}, contract.ErrNotFound
	}
	// table comes from the constant map, never from input.
	query := fmt.Sprintf(`
		SELECT id, title, original_title, $2::text AS type, info, genres, countries, poster_url,
			external_source, external_id, created_by
		FROM %s
		WHERE id = $1
	`, table)
	item, err := scanItem(r.pool.QueryRow(ctx, query, key.ID, key.Type))
	if errors.Is(err, pgx.ErrNoRows) {
		return ports.MediaObject{}, contract.ErrNotFound
	}
	if err != nil {
		return ports.MediaObject{}, fmt.Errorf("get media object: %w", err)
	}
	return item, nil
}

func (r *Repository) Search(ctx context.Context, text, typeCode string, limit int) ([]ports.MediaObject, error) {
	if r == nil || r.pool == nil {
		return nil, contract.ErrInvalid
	}
	// Without a type the view unions all tables; with a type only its own table is read.
	// The relation name comes from the constant map, never from input.
	relation := "catalog_items"
	typeExpr := "type"
	args := []any{escapeLike(text), limit}
	if typeCode != "" {
		table, ok := infrastructure.Table(typeCode)
		if !ok {
			return nil, contract.FieldError{Field: "type", Index: -1}
		}
		relation = table
		typeExpr = "$3::text"
		args = append(args, typeCode)
	}
	query := fmt.Sprintf(`
		SELECT id, title, original_title, %s AS type, info, genres, countries, poster_url,
			external_source, external_id, created_by
		FROM %s
		WHERE ($1::text = '' OR title ILIKE '%%' || $1 || '%%' ESCAPE '\'
			OR original_title ILIKE '%%' || $1 || '%%' ESCAPE '\')
		ORDER BY created_at DESC
		LIMIT $2
	`, typeExpr, relation)
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("search media objects: %w", err)
	}
	return collect(rows)
}

func (r *Repository) ByExternal(ctx context.Context, source, id string) (ports.MediaObject, error) {
	if r == nil || r.pool == nil {
		return ports.MediaObject{}, contract.ErrInvalid
	}
	item, err := scanItem(r.pool.QueryRow(ctx, `
		SELECT id, title, original_title, type, info, genres, countries, poster_url,
			external_source, external_id, created_by
		FROM catalog_items
		WHERE external_source = $1 AND external_id = $2
		ORDER BY created_at, id
		LIMIT 1
	`, source, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return ports.MediaObject{}, contract.ErrNotFound
	}
	if err != nil {
		return ports.MediaObject{}, fmt.Errorf("find media object by its source: %w", err)
	}
	return item, nil
}

func (r *Repository) SameName(ctx context.Context, typeCode, title, original string, limit int) ([]ports.MediaObject, error) {
	if r == nil || r.pool == nil {
		return nil, contract.ErrInvalid
	}
	table, ok := infrastructure.Table(typeCode)
	if !ok {
		return nil, contract.FieldError{Field: "type", Index: -1}
	}
	// table comes from the constant map, never from input.
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`
		SELECT id, title, original_title, $1::text AS type, info, genres, countries, poster_url,
			external_source, external_id, created_by
		FROM %s
		WHERE lower(title) IN (lower($2), lower($3)) OR lower(original_title) IN (lower($2), lower($3))
		ORDER BY created_at, id
		LIMIT $4
	`, table), typeCode, title, cmp.Or(original, title), limit)
	if err != nil {
		return nil, fmt.Errorf("find media objects by name: %w", err)
	}
	return collect(rows)
}

func (r *Repository) Added(ctx context.Context, after *ports.AddedCursor, limit int) ([]ports.AddedTitle, error) {
	if r == nil || r.pool == nil {
		return nil, contract.ErrInvalid
	}
	var at *time.Time
	var id *uuid.UUID
	if after != nil {
		at, id = &after.At, &after.ID
	}
	rows, err := r.pool.Query(ctx, `
		SELECT c.id, c.title, c.original_title, c.type, c.info, c.genres, c.countries, c.poster_url,
			c.external_source, c.external_id, c.created_by, c.created_at, COALESCE(u.username, '')
		FROM catalog_items c
		JOIN users u ON u.id = c.created_by
		WHERE $1::timestamptz IS NULL OR (c.created_at, c.id) < ($1, $2::uuid)
		ORDER BY c.created_at DESC, c.id DESC
		LIMIT $3
	`, at, id, limit)
	if err != nil {
		return nil, fmt.Errorf("list added media objects: %w", err)
	}
	defer rows.Close()
	out := make([]ports.AddedTitle, 0)
	for rows.Next() {
		var added ports.AddedTitle
		if added.MediaObject, err = scanItem(rows, &added.AddedAt, &added.Username); err != nil {
			return nil, fmt.Errorf("scan added media object: %w", err)
		}
		added.AddedBy = *added.CreatedBy
		out = append(out, added)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list added media objects: %w", err)
	}
	return out, nil
}

func collect(rows pgx.Rows) ([]ports.MediaObject, error) {
	defer rows.Close()
	out := make([]ports.MediaObject, 0)
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, fmt.Errorf("scan media object: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read media objects: %w", err)
	}
	return out, nil
}

// scanItem reads the columns of a work and then the extra ones.
func scanItem(row pgx.Row, extra ...any) (ports.MediaObject, error) {
	var item ports.MediaObject
	var original, poster, source, externalID *string
	var createdBy *uuid.UUID
	err := row.Scan(append([]any{
		&item.ID, &item.Title, &original, &item.Type, &item.Info, &item.Genres, &item.Countries, &poster,
		&source, &externalID, &createdBy,
	}, extra...)...)
	if err != nil {
		return ports.MediaObject{}, err
	}
	if original != nil {
		item.OriginalTitle = *original
	}
	if poster != nil {
		item.PosterURL = *poster
	}
	if source != nil {
		item.ExternalSource = *source
	}
	if externalID != nil {
		item.ExternalID = *externalID
	}
	item.CreatedBy = createdBy
	return item, nil
}

func escapeLike(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `%`, `\%`)
	value = strings.ReplaceAll(value, `_`, `\_`)
	return value
}
