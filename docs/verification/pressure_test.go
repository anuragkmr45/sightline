// Run from application/relay with
// go test -count=3 -v ../../docs/verification/{relay_flow,pressure}_test.go
package verification_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"sightline.local/application/relay"
	"sightline.local/application/relay/cv"
)

// Pause exactly at the store boundary. The normal relay writer still owns
// serialization, queue admission, counters and the call into SQLite.
type heldStore struct {
	db          *relay.Database
	once        sync.Once
	entered     chan struct{}
	resume      chan struct{}
	commitFirst bool
}

func (s *heldStore) StoreAgentEventContext(ctx context.Context, id string, data, meta map[string]any, at time.Time) error {
	if s.commitFirst {
		if err := s.db.StoreAgentEventContext(ctx, id, data, meta, at); err != nil {
			return err
		}
	}
	s.once.Do(func() {
		close(s.entered)
		select {
		case <-ctx.Done():
		case <-s.resume:
		}
	})
	if ctx.Err() != nil || s.commitFirst {
		return ctx.Err()
	}
	return s.db.StoreAgentEventContext(ctx, id, data, meta, at)
}

func TestStalledStoreAccounting(t *testing.T) {
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "pressure.db")
	outboxPath := filepath.Join(dataDir, "alerts.db")
	db, err := relay.NewDatabase(dbPath)
	check(t, err)
	defer db.Close()
	a, err := relay.NewAgentTable(db.DB).CreateAgent("PPE", "Inspect equipment", pool, []string{"gate"}, 1)
	check(t, err)
	s := &heldStore{db: db, entered: make(chan struct{}), resume: make(chan struct{})}
	release := sync.OnceFunc(func() { close(s.resume) })
	defer release()
	bus := cv.NewCVEventBus()
	registry := cv.NewCVWorkerRegistry(bus, nil)
	outbox, err := cv.OpenAlertOutbox(outboxPath, s)
	check(t, err)
	registry.SetAlertOutbox(outbox)
	server := httptest.NewServer(http.HandlerFunc(registry.HandleWebSocket))
	defer server.Close()
	client := register(t, server.URL)
	defer func() {
		client.socket.Close()
		stopAlertFixture(registry.ShutdownAlerts)
	}()
	const total = 300
	wantIDs := make(map[string]struct{}, total)
	started := time.Now()
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("violation-%03d", i)
		wantIDs[id] = struct{}{}
		payload := map[string]any{
			"agent_id": a.ID, "service_id": "gate", "frame_id": id,
			"data":     map[string]any{"summary": "synthetic violation"},
			"metadata": map[string]any{"event_id": id, "agent_type": "ppe", "has_violations": true},
		}
		check(t, client.socket.SetWriteDeadline(time.Now().Add(bulkAlertStall)))
		check(t, client.socket.WriteJSON(map[string]any{"type": "event", "data": payload}))
		if i == 0 {
			select {
			case <-s.entered:
			case <-time.After(bulkAlertStall):
				t.Fatal("no write started")
			}
		}
	}

	// Send on the same socket before waiting for the alerts to be admitted.
	const overlayFrame = "overlay-while-paused"
	overlay := map[string]any{
		"agent_id": a.ID, "service_id": "gate", "frame_id": overlayFrame,
		"data":     map[string]any{"boxes": []any{[]float64{0.1, 0.2, 0.3, 0.4}}},
		"metadata": map[string]any{"agent_type": "ppe", "has_violations": false, "realtime_only": true},
	}
	overlayDeadline := time.Now().Add(5 * time.Second)
	check(t, client.socket.SetWriteDeadline(overlayDeadline))
	check(t, client.socket.WriteJSON(map[string]any{"type": "event", "data": overlay}))
	for received := false; !received; {
		if !time.Now().Before(overlayDeadline) {
			t.Fatalf("same-socket overlay did not arrive within 5s: %+v", registry.GetPersistRuntimeStats())
		}
		for _, event := range bus.GetWorkerEvents(0) {
			if event.Data["frame_id"] == overlayFrame {
				received = true
				break
			}
		}
		if !received {
			time.Sleep(50 * time.Millisecond)
		}
	}

	waitForBulkAlerts(t, "burst admission", total, started, func() (int, cv.PersistRuntimeStats) {
		return len(bus.GetWorkerEvents(0)) - 1, registry.GetPersistRuntimeStats()
	})
	if stats := registry.GetPersistRuntimeStats(); stats.Pending != total || stats.Dropped != 0 || stats.Success != 0 {
		t.Fatalf("while history is paused: %+v", stats)
	}
	for _, event := range bus.GetWorkerEvents(0) {
		if event.Data["frame_id"] == overlayFrame {
			continue
		}
		if _, ok := wantIDs[event.EventID]; !ok || event.SuppressAlert {
			t.Fatalf("unexpected, duplicate, or suppressed alert: %+v", event)
		}
		delete(wantIDs, event.EventID)
	}
	if len(wantIDs) != 0 {
		t.Fatalf("%d alerts were missing before restart", len(wantIDs))
	}

	// Cancel the blocked history write while all 300 rows are still on disk.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := registry.DrainAlerts(ctx); err != context.Canceled {
		t.Fatalf("drain after interrupted history write: %v", err)
	}
	waitForInterruptedOutbox(t, outbox)
	server.Close()
	check(t, db.Close())

	reopened, err := relay.NewDatabase(dbPath)
	check(t, err)
	defer reopened.Close()
	recovered, err := cv.OpenAlertOutbox(outboxPath, reopened)
	check(t, err)
	defer stopAlertFixture(recovered.Close)
	registry.SetAlertOutbox(recovered)
	waitForBulkAlerts(t, "restart recovery", total, time.Now(), func() (int, cv.PersistRuntimeStats) {
		stats := registry.GetPersistRuntimeStats()
		return int(stats.Success), stats
	})
	waitForClosedOutbox(t, recovered)
	for i := 0; i < total; i++ {
		assertStoredCount(t, reopened, a.ID, fmt.Sprintf("violation-%03d", i), 1)
	}
	if stats := registry.GetPersistRuntimeStats(); stats.Available || stats.Pending != 0 || stats.Dropped != 0 || stats.Success != total {
		t.Fatalf("after reopening outbox: %+v", stats)
	}
	t.Logf("received=%d recovered=%d, with every alert ID stored once", total, total)
}

const bulkAlertStall = 45 * time.Second

func waitForBulkAlerts(t *testing.T, phase string, total int, started time.Time, progress func() (int, cv.PersistRuntimeStats)) {
	t.Helper()
	deadline, hasDeadline := t.Deadline()
	lastProgress := started
	lastCount := 0
	for {
		count, stats := progress()
		if stats.Dropped != 0 || count > total || stats.Pending > uint64(total) {
			t.Fatalf("%s: incorrect accounting: completed=%d/%d stats=%+v", phase, count, total, stats)
		}
		now := time.Now()
		if count == total {
			t.Logf("%s: completed=%d/%d elapsed=%v stats=%+v", phase, count, total, now.Sub(started), stats)
			return
		}
		if count > lastCount {
			lastCount, lastProgress = count, now
		}
		if now.Sub(lastProgress) >= bulkAlertStall || (hasDeadline && !now.Before(deadline)) {
			t.Fatalf("%s timed out: completed=%d/%d stats=%+v elapsed=%v since_last_progress=%v", phase, count, total, stats, now.Sub(started), now.Sub(lastProgress))
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func stopAlertFixture(close func(context.Context) error) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = close(ctx)
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = close(ctx)
}

func TestAlertReplayAfterHistoryCommit(t *testing.T) {
	dataDir := t.TempDir()
	db, err := relay.NewDatabase(filepath.Join(dataDir, "history.db"))
	check(t, err)
	defer db.Close()
	a, err := relay.NewAgentTable(db.DB).CreateAgent("PPE", "Inspect equipment", pool, []string{"gate"}, 1)
	check(t, err)
	stopOutbox := func(outbox *cv.AlertOutbox) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_ = outbox.Close(ctx)
		ctx, cancel = context.WithTimeout(context.Background(), bulkAlertStall)
		defer cancel()
		_ = outbox.Close(ctx)
		if ctx.Err() != nil {
			t.Errorf("outbox did not close during cleanup: %v", ctx.Err())
		}
	}
	gate := &heldStore{db: db, entered: make(chan struct{}), resume: make(chan struct{}), commitFirst: true}
	outboxPath := filepath.Join(dataDir, "outbox.db")
	outbox, err := cv.OpenAlertOutbox(outboxPath, gate)
	check(t, err)
	defer stopOutbox(outbox)
	bus := cv.NewCVEventBus()
	registry := cv.NewCVWorkerRegistry(bus, nil)
	registry.SetAlertOutbox(outbox)
	server := httptest.NewServer(http.HandlerFunc(registry.HandleWebSocket))
	defer server.Close()
	client := register(t, server.URL)
	defer client.socket.Close()
	alert := map[string]any{
		"type": "event",
		"data": map[string]any{
			"agent_id": a.ID, "service_id": "gate", "frame_id": "frame",
			"data":     map[string]any{"summary": "synthetic violation"},
			"metadata": map[string]any{"agent_type": "ppe", "has_violations": true, "engine_job_id": "job"},
		},
	}
	sendAlert := func() time.Time {
		started := time.Now()
		check(t, client.socket.SetWriteDeadline(started.Add(bulkAlertStall)))
		check(t, client.socket.WriteJSON(alert))
		return started
	}
	waitForEvents := func(phase string, total int, started time.Time) {
		waitForBulkAlerts(t, phase, total, started, func() (int, cv.PersistRuntimeStats) {
			return len(bus.GetWorkerEvents(0)), registry.GetPersistRuntimeStats()
		})
	}
	sendAlert()
	select {
	case <-gate.entered:
	case <-time.After(bulkAlertStall):
		t.Fatal("history did not commit the first alert")
	}
	waitForEvents("duplicate delivery", 2, sendAlert())
	events := bus.GetWorkerEvents(0)
	if events[0].EventID != events[1].EventID || !events[1].SuppressAlert || events[0].SuppressAlert {
		t.Fatalf("unrecognized duplicate: %+v", events)
	}
	assertStoredCount(t, db, a.ID, events[0].EventID, 1)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := registry.DrainAlerts(ctx); err != context.Canceled {
		t.Fatalf("interruption after history commit: %v", err)
	}
	closeCtx, stop := context.WithTimeout(context.Background(), bulkAlertStall)
	err = outbox.Close(closeCtx)
	stop()
	if err == nil || err == context.DeadlineExceeded {
		t.Fatalf("expected stopped writer with a pending alert, got %v", err)
	}
	replayStarted := time.Now()
	recovered, err := cv.OpenAlertOutbox(outboxPath, db)
	check(t, err)
	defer stopOutbox(recovered)
	registry.SetAlertOutbox(recovered)
	waitForBulkAlerts(t, "replay acknowledgment", 1, replayStarted, func() (int, cv.PersistRuntimeStats) {
		stats := registry.GetPersistRuntimeStats()
		return int(stats.Success), stats
	})
	if stats := registry.GetPersistRuntimeStats(); stats.Pending != 0 || stats.Success != 1 || stats.Dropped != 0 {
		t.Fatalf("incorrect replay accounting: %+v", stats)
	}
	assertStoredCount(t, db, a.ID, events[0].EventID, 1)

	waitForEvents("duplicate after replay", 3, sendAlert())
	if event := bus.GetWorkerEvents(0)[2]; !event.SuppressAlert || event.EventID != events[0].EventID {
		t.Fatalf("replayed ID was accepted again: %+v", event)
	}
	waitForClosedOutbox(t, recovered)
	assertStoredCount(t, db, a.ID, events[0].EventID, 1)
}

func waitForInterruptedOutbox(t *testing.T, outbox *cv.AlertOutbox) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := outbox.Close(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("expected stopped writer with preserved pending alerts, got %v", err)
	}
}

func waitForClosedOutbox(t *testing.T, outbox *cv.AlertOutbox) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	check(t, outbox.Close(ctx))
}

func assertStoredCount(t *testing.T, db *relay.Database, agent, id string, want int) {
	t.Helper()
	var stored int
	check(t, db.QueryRow("SELECT COUNT(*) FROM agent_events WHERE agent_id = ? AND id = ?", agent, id).Scan(&stored))
	if stored != want {
		t.Fatalf("alert %s stored %d times, want %d", id, stored, want)
	}
}
