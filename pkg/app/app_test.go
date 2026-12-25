package app

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"golang.org/x/sync/errgroup"
)

func TestEveryKeepsGoingAfterAFailure(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	a := &App{Log: slog.New(slog.DiscardHandler)}
	a.group, a.groupCtx = errgroup.WithContext(ctx)
	runs := 0
	a.Every("tidy", time.Millisecond, func(context.Context) error {
		if runs++; runs == 3 {
			stop()
		}
		return errors.New("database away")
	})
	if err := a.group.Wait(); err != nil || runs != 3 {
		t.Fatalf("runs %d, err %v; want 3 and nil", runs, err)
	}
}
