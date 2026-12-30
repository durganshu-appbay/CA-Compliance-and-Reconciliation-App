package tally

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/llm"
)

// ScheduledSyncArgs is River's job for the scheduled sync. It carries nothing: each run syncs
// every linked company.
type ScheduledSyncArgs struct{}

func (ScheduledSyncArgs) Kind() string { return "tally_scheduled_sync" }

// ScheduledSyncWorker runs the scheduled sync.
type ScheduledSyncWorker struct {
	river.WorkerDefaults[ScheduledSyncArgs]
	svc *Service
}

func (w *ScheduledSyncWorker) Work(ctx context.Context, _ *river.Job[ScheduledSyncArgs]) error {
	return w.svc.SyncAllChanges(ctx, time.Now())
}

// SyncAllChanges syncs the changes of the financial year containing now for every linked
// company, as no user (the screen shows "Schedule"). A year with no full sync yet is skipped:
// a person runs the first one. A sync that fails is recorded by Sync and the others go on.
func (s *Service) SyncAllChanges(ctx context.Context, now time.Time) error {
	links, err := dbgen.New(s.pool).AllTallyLinks(ctx)
	if err != nil {
		return err
	}
	fy := FYOf(now).String()
	for _, l := range links {
		_, err := s.Sync(ctx, auth.User{FirmID: l.FirmID}, l.CompanyID, fy, Changes)
		switch {
		case err == nil, errors.Is(err, ErrNeedFullSync):
		case ctx.Err() != nil:
			return ctx.Err()
		default:
			// No company name or data here: the failure itself is in tally_syncs.
			slog.Warn("scheduled tally sync failed", "company", l.CompanyID, "fy", fy)
		}
	}
	return nil
}

// NewScheduler returns a River client that runs SyncAllChanges every interval (plan 2.2) when
// every is not 0, and the language model's jobs when ai is not nil (then svc queues them). It
// runs on the server's pool; River's tables are created by the migrations. With several
// servers, River's leader election runs each scheduled job once.
func NewScheduler(pool *pgxpool.Pool, svc *Service, every time.Duration, ai llm.Source) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, &ScheduledSyncWorker{svc: svc})
	if ai != nil {
		river.AddWorker(workers, &SuggestCategoriesWorker{svc: svc, ai: ai})
	}
	var periodic []*river.PeriodicJob
	if every > 0 {
		periodic = append(periodic, river.NewPeriodicJob(river.PeriodicInterval(every), func() (river.JobArgs, *river.InsertOpts) {
			return ScheduledSyncArgs{}, &river.InsertOpts{MaxAttempts: 1}
		}, nil))
	}
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:       map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 1}},
		Workers:      workers,
		PeriodicJobs: periodic,
		Logger:       slog.Default(),
	})
	if err == nil && ai != nil {
		svc.UseJobs(client, ai)
	}
	return client, err
}
