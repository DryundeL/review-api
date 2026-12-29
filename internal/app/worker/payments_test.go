package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type syncFunc func(ctx context.Context) error

func (f syncFunc) SyncPayments(ctx context.Context) error { return f(ctx) }

type relayFunc func()

func (f relayFunc) RelayPending(context.Context, int) (int, error) {
	f()
	return 0, nil
}

func TestPaymentsAreCheckedAtStartAndDaily(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var runs, running atomic.Int32
		ctx, stop := context.WithCancel(t.Context())
		app := &App{log: slog.New(slog.NewTextHandler(io.Discard, nil)), Payments: syncFunc(func(context.Context) error {
			if running.Add(1) != 1 {
				t.Error("two checks at once")
			}
			defer running.Add(-1)
			runs.Add(1)
			time.Sleep(time.Minute)
			return errors.New("telegram down")
		})}
		done := make(chan struct{})
		go func() {
			defer close(done)
			app.syncPayments(ctx)
		}()
		for want := int32(1); want <= 3; want++ {
			synctest.Wait()
			if got := runs.Load(); got != want {
				t.Fatalf("runs = %d, want %d", got, want)
			}
			time.Sleep(24 * time.Hour)
		}
		stop()
		<-done
	})
}

func TestAHangingCheckIsCutOff(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		start, called := time.Now(), false
		app := &App{log: slog.New(slog.NewTextHandler(io.Discard, nil)), Payments: syncFunc(func(ctx context.Context) error {
			called = true
			<-ctx.Done()
			if took := time.Since(start); took != paymentSyncTimeout {
				t.Errorf("cut off after %v", took)
			}
			stop()
			return ctx.Err()
		})}
		app.syncPayments(ctx)
		if !called {
			t.Error("no check")
		}
	})
}

func TestCheckDoesNotDelayTheRelay(t *testing.T) {
	t.Parallel()
	// The pool connects only when used.
	pool, err := pgxpool.New(t.Context(), "postgres://localhost:1/none")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	relays, ended := 0, false
	app := &App{
		DB: pool, log: slog.New(slog.NewTextHandler(io.Discard, nil)), interval: time.Millisecond, batch: 1,
		Payments: syncFunc(func(ctx context.Context) error {
			<-ctx.Done()
			time.Sleep(10 * time.Millisecond)
			ended = true
			return ctx.Err()
		}),
		Relayer: relayFunc(func() {
			if relays++; relays == 5 {
				stop()
			}
		}),
	}
	if err := app.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if relays < 5 || !ended {
		t.Fatalf("relays = %d, check ended before shutdown = %v", relays, ended)
	}
}
