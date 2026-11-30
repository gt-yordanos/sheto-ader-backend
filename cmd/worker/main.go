package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/shetoader/backend/internal/money"
	"github.com/shetoader/backend/internal/platform/config"
	platformdb "github.com/shetoader/backend/internal/platform/db"
	"github.com/shetoader/backend/internal/platform/idempotency"
	"github.com/shetoader/backend/internal/platform/logger"
	"github.com/shetoader/backend/internal/subscription"
	"github.com/shetoader/backend/internal/verify"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	log := logger.New(cfg.AppEnv, cfg.AppVersion, cfg.LogLevel)
	pool, err := platformdb.New(ctx, cfg)
	if err != nil {
		log.Error("database_connect_failed", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	verifySvc, err := verify.NewService(pool, verify.ConfigFromPlatform(cfg))
	if err != nil {
		log.Error("verification_init_failed", "error", err)
		os.Exit(1)
	}
	if err := verifySvc.Start(ctx); err != nil {
		log.Error("verification_registry_start_failed", "error", err)
		os.Exit(1)
	}

	log.Info("worker_ready")

	moneySvc := money.NewService(pool)
	subscriptionSvc := subscription.NewService(pool)
	idemStore := idempotency.NewStore(pool)
	pingTicker := time.NewTicker(30 * time.Second)
	purgeTicker := time.NewTicker(time.Hour)
	verifyTicker := time.NewTicker(30 * time.Second)
	probeTicker := time.NewTicker(2 * time.Minute)
	rawPurgeTicker := time.NewTicker(24 * time.Hour)
	rollupTicker := time.NewTicker(time.Duration(cfg.RollupReconcileSeconds) * time.Second)
	reminderTicker := time.NewTicker(time.Hour)
	defer pingTicker.Stop()
	defer purgeTicker.Stop()
	defer verifyTicker.Stop()
	defer probeTicker.Stop()
	defer rawPurgeTicker.Stop()
	defer rollupTicker.Stop()
	defer reminderTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Info("worker_stopped")
			return
		case <-purgeTicker.C:
			purgeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			deleted, err := idemStore.Purge(purgeCtx, 7*24*time.Hour)
			cancel()
			if err != nil {
				log.Warn("idempotency_purge_failed", "error", err)
			} else if deleted > 0 {
				log.Info("idempotency_purged", "rows", deleted)
			}
		case <-pingTicker.C:
			pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			if err := platformdb.Ping(pingCtx, pool); err != nil {
				log.Warn("database_ping_failed", "error", err)
			}
			cancel()
		case <-verifyTicker.C:
			jobCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			updated, err := verifySvc.Reverify(jobCtx)
			cancel()
			if err != nil {
				log.Warn("verification_reverify_failed", "error", err)
			} else if updated > 0 {
				log.Info("verification_reverified", "rows", updated)
			}
		case <-probeTicker.C:
			jobCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			updated, err := verifySvc.Probe(jobCtx)
			cancel()
			if err != nil {
				log.Warn("verification_probe_failed", "error", err)
			} else if updated > 0 {
				log.Info("verification_probed", "rows", updated)
			}
		case <-rawPurgeTicker.C:
			jobCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			deleted, err := verifySvc.PurgeRaw(jobCtx, cfg.RawMinRetentionDays)
			cancel()
			if err != nil {
				log.Warn("verification_raw_purge_failed", "error", err)
			} else if deleted > 0 {
				log.Info("verification_raw_purged", "rows", deleted)
			}
		case <-rollupTicker.C:
			jobCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			since := time.Now().UTC().AddDate(0, 0, -7)
			updated, err := moneySvc.Reconcile(jobCtx, since)
			cancel()
			if err != nil {
				log.Warn("rollup_reconcile_failed", "error", err)
			} else if updated > 0 {
				log.Info("rollup_reconciled", "rows", updated)
			}
		case <-reminderTicker.C:
			jobCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			emitted, err := subscriptionSvc.GenerateReminders(jobCtx)
			cancel()
			if err != nil {
				log.Warn("subscription_reminders_failed", "error", err)
			} else if emitted > 0 {
				log.Info("subscription_reminders_generated", "rows", emitted)
			}
		}
	}
}
