package services

import (
	"context"
	"log/slog"
	"time"
)

// expiredRefreshTokenStore remove refresh tokens já expirados.
type expiredRefreshTokenStore interface {
	DeleteExpired(ctx context.Context, now time.Time) (int64, error)
}

// RunRefreshTokenCleanup remove refresh tokens expirados na inicialização e a cada interval.
// Bloqueia até ctx ser cancelado. O PostgreSQL não tem TTL nativo.
func RunRefreshTokenCleanup(ctx context.Context, store expiredRefreshTokenStore, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		purgeExpiredRefreshTokens(ctx, store)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func purgeExpiredRefreshTokens(ctx context.Context, store expiredRefreshTokenStore) {
	removed, err := store.DeleteExpired(ctx, time.Now().UTC())
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("Refresh token cleanup failed", "error", err)
		}
		return
	}
	if removed > 0 {
		slog.Info("Expired refresh tokens removed", "count", removed)
	}
}
