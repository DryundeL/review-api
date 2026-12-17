package write_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/domain"
	"review-api/internal/modules/library/internal/infrastructure/testdb"
	"review-api/internal/modules/library/internal/infrastructure/write"
)

func TestMarkKeepsFirstTimeAndUnmarkIsIdempotent(t *testing.T) {
	pool := testdb.Pool(t, 0)
	ctx := context.Background()
	repo := write.NewRepository(pool)
	item := domain.Completion{UserID: testdb.User(t, pool, 1), Media: catalogcontract.Key{Type: "movie", ID: testdb.Movie(t, pool, "M")}}
	first, err := repo.Mark(ctx, item)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	again, err := repo.Mark(ctx, item)
	if err != nil || !again.Equal(first) {
		t.Fatalf("second mark: %v, %v (first %v)", again, err, first)
	}
	for i := 0; i < 2; i++ {
		if err := repo.Unmark(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM user_completions`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows %d, %v", n, err)
	}
}

func TestMarkUnknownWorkIsNotFound(t *testing.T) {
	pool := testdb.Pool(t, 0)
	repo := write.NewRepository(pool)
	item := domain.Completion{UserID: testdb.User(t, pool, 1), Media: catalogcontract.Key{Type: "movie", ID: uuid.New()}}
	if _, err := repo.Mark(context.Background(), item); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	// A real movie id under the wrong type is just as unknown.
	item.Media = catalogcontract.Key{Type: "game", ID: testdb.Movie(t, pool, "M")}
	if _, err := repo.Mark(context.Background(), item); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("want ErrNotFound for type mismatch, got %v", err)
	}
}
