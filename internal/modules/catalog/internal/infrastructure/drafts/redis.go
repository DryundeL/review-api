// Package drafts keeps titles read from a source between a look-up and the adding.
package drafts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"review-api/internal/modules/catalog/internal/domain"
)

const keep = time.Hour

type Redis struct{ client *redis.Client }

func New(client *redis.Client) *Redis { return &Redis{client: client} }

func key(link domain.SourceLink) string {
	sum := sha256.Sum256([]byte(link.ID))
	return "catalog:draft:" + string(link.Site) + ":" + hex.EncodeToString(sum[:])
}

func (r *Redis) Get(ctx context.Context, link domain.SourceLink) (domain.Draft, bool) {
	if r.client == nil {
		return domain.Draft{}, false
	}
	raw, err := r.client.Get(ctx, key(link)).Bytes()
	if err != nil {
		return domain.Draft{}, false
	}
	var draft domain.Draft
	return draft, json.Unmarshal(raw, &draft) == nil
}

// Put only saves a second request to the source, so a failure is not an error.
func (r *Redis) Put(ctx context.Context, link domain.SourceLink, draft domain.Draft) {
	if r.client == nil {
		return
	}
	raw, err := json.Marshal(draft)
	if err == nil {
		err = r.client.Set(ctx, key(link), raw, keep).Err()
	}
	if err != nil {
		slog.WarnContext(ctx, "catalog draft is not kept", "error", err)
	}
}
