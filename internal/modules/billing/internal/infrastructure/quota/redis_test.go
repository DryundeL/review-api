package quota

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestNoLinksWithoutRedis(t *testing.T) {
	t.Parallel()
	if ok, err := NewRedis(nil).Allow(context.Background(), uuid.New()); ok || err == nil {
		t.Fatalf("allowed = %v, err = %v", ok, err)
	}
}
