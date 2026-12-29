package cv

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mattn/go-sqlite3"
)

type discardAlertStore struct{}

const alertTestTimeout = 30 * time.Second

func (discardAlertStore) StoreAgentEventContext(context.Context, string, map[string]interface{}, map[string]interface{}, time.Time) error {
	return nil
}

type alertAdmissionResult struct {
	accepted bool
	err      error
}

func enqueueTestAlert(ctx context.Context, outbox *AlertOutbox, record alertRecord) (bool, error) {
	result := make(chan alertAdmissionResult, 1)
	if err := outbox.submit(record, func(accepted bool, err error) {
		result <- alertAdmissionResult{accepted, err}
	}); err != nil {
		return false, err
	}
	select {
	case outcome := <-result:
		return outcome.accepted, outcome.err
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

type selectiveAlertStore struct {
	recovered atomic.Bool
}

func (s *selectiveAlertStore) StoreAgentEventContext(_ context.Context, agentID string, _ map[string]interface{}, _ map[string]interface{}, _ time.Time) error {
	if agentID == "A" && !s.recovered.Load() {
		return errors.New("history rejected A")
	}
	return nil
}

func TestAlertOutboxRetriesFailedRecordWithoutBlockingLaterRecord(t *testing.T) {
	store := &selectiveAlertStore{}
	outbox, err := OpenAlertOutbox(filepath.Join(t.TempDir(), "outbox.db"), store)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), alertTestTimeout)
	defer cancel()
	defer func() {
		store.recovered.Store(true)
		cleanup, stop := context.WithTimeout(context.Background(), alertTestTimeout)
		defer stop()
		_ = outbox.Close(cleanup)
	}()
	enqueue := func(id string) (bool, error) {
		return enqueueTestAlert(ctx, outbox, alertRecord{ID: id, AgentID: id, CreatedAt: time.Now()})
	}
	waitFor := func(condition func(PersistRuntimeStats) bool) {
		t.Helper()
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for {
			stats := outbox.stats()
			if condition(stats) {
				return
			}
			select {
			case <-ticker.C:
			case <-ctx.Done():
				t.Fatalf("timed out waiting for alert delivery state: %+v", stats)
			}
		}
	}
	if accepted, err := enqueue("A"); !accepted || err != nil {
		t.Fatalf("could not admit A: accepted=%v err=%v", accepted, err)
	}
	waitFor(func(stats PersistRuntimeStats) bool {
		return stats.Available && stats.Pending == 1 && stats.Success == 0 && stats.Failure > 0
	})
	if accepted, err := enqueue("B"); !accepted || err != nil {
		t.Fatalf("could not admit B: accepted=%v err=%v", accepted, err)
	}
	waitFor(func(stats PersistRuntimeStats) bool {
		return stats.Available && stats.Pending == 1 && stats.Success == 1 && stats.Failure > 0
	})

	closed := make(chan error, 1)
	go func() { closed <- outbox.Close(ctx) }()
	waitFor(func(stats PersistRuntimeStats) bool {
		return !stats.Available && stats.Pending == 1 && stats.Success == 1
	})
	if accepted, err := enqueue("late"); accepted || err == nil {
		t.Fatalf("sealed outbox did not reject new alert: accepted=%v err=%v", accepted, err)
	}
	store.recovered.Store(true)
	if err := <-closed; err != nil {
		t.Fatalf("close did not drain A after it recovered: %v", err)
	}
	if stats := outbox.stats(); stats.Available || stats.Pending != 0 || stats.Success != 2 || stats.Failure == 0 {
		t.Fatalf("unexpected final alert delivery state: %+v", stats)
	}
	cancel()
	if err := outbox.Close(ctx); err != nil {
		t.Fatalf("repeated close of a drained outbox: %v", err)
	}
}

func TestAlertOutboxCommitsQueuedAlertsBeforeClose(t *testing.T) {
	outbox, err := OpenAlertOutbox(filepath.Join(t.TempDir(), "outbox.db"), discardAlertStore{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), alertTestTimeout)
	defer cancel()
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), alertTestTimeout)
		defer stop()
		_ = outbox.Close(cleanup)
	}()
	results := make(chan alertAdmissionResult, 3)
	func() {
		outbox.mu.Lock()
		defer outbox.mu.Unlock()
		for _, id := range []string{"A", "A", "B"} {
			if err := outbox.submit(alertRecord{ID: id}, func(accepted bool, err error) {
				results <- alertAdmissionResult{accepted, err}
			}); err != nil {
				t.Fatal(err)
			}
		}
		select {
		case result := <-results:
			t.Fatalf("admission completed before commit: %+v", result)
		default:
		}
	}()
	if err := outbox.Close(ctx); err != nil {
		t.Fatal(err)
	}
	for _, accepted := range []bool{true, false, true} {
		select {
		case result := <-results:
			if result.err != nil || result.accepted != accepted {
				t.Fatalf("expected accepted=%v, got %+v", accepted, result)
			}
		default:
			t.Fatal("close returned before an admission completed")
		}
	}
	if stats := outbox.stats(); stats.Available || stats.Pending != 0 || stats.Success != 2 || stats.Failure != 0 {
		t.Fatalf("unexpected final state: %+v", stats)
	}
}

func TestAlertOutboxRejectsNewRecordWhenFull(t *testing.T) {
	outbox, err := OpenAlertOutbox(filepath.Join(t.TempDir(), "outbox.db"), discardAlertStore{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), alertTestTimeout)
		defer cancel()
		if err := outbox.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	var journalMode string
	if err := outbox.db.QueryRow("PRAGMA journal_mode").Scan(&journalMode); err != nil || journalMode != "wal" {
		t.Fatalf("outbox did not enable WAL: mode=%q err=%v", journalMode, err)
	}
	var synchronous int
	if err := outbox.db.QueryRow("PRAGMA synchronous").Scan(&synchronous); err != nil || synchronous != 2 {
		t.Fatalf("outbox did not enable synchronous FULL: level=%d err=%v", synchronous, err)
	}
	var pages int
	if err := outbox.db.QueryRow("PRAGMA page_count").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if pages < 1 || pages > 10 {
		t.Fatalf("unexpected empty database page count: %d", pages)
	}
	var maxPages int
	if err := outbox.db.QueryRow("PRAGMA max_page_count = 10").Scan(&maxPages); err != nil || maxPages != 10 {
		t.Fatalf("outbox did not enforce the test page limit: pages=%d err=%v", maxPages, err)
	}
	record := alertRecord{
		ID: "large", AgentID: "agent", CreatedAt: time.Now(),
		Data: map[string]interface{}{"text": strings.Repeat("x", 100*1024)},
	}
	ctx, cancel := context.WithTimeout(context.Background(), alertTestTimeout)
	defer cancel()
	accepted, err := enqueueTestAlert(ctx, outbox, record)
	var sqliteErr sqlite3.Error
	if accepted || !errors.As(err, &sqliteErr) || sqliteErr.Code != sqlite3.ErrFull {
		t.Fatalf("expected rejection by full SQLite file, accepted=%v err=%v", accepted, err)
	}
	if stats := outbox.stats(); stats.Pending != 0 || stats.Success != 0 {
		t.Fatalf("rejected alert entered the delivery queue: %+v", stats)
	}
}
