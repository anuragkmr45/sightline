package cv

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type AgentEventStorage interface {
	StoreAgentEventContext(context.Context, string, map[string]interface{}, map[string]interface{}, time.Time) error
}

type alertRecord struct {
	ID        string
	AgentID   string
	Data      map[string]interface{}
	Metadata  map[string]interface{}
	CreatedAt time.Time
}

const (
	alertRetryDelay = time.Second
	alertBatchDelay = 15 * time.Millisecond
	alertBatchSize  = 64
	alertBufferSize = 512
)

type alertAdmission struct {
	id      string
	payload []byte
	finish  func(bool, error)
}

// AlertOutbox commits alerts to a local SQLite file independent of the history database.
type AlertOutbox struct {
	db     *sql.DB
	store  AgentEventStorage
	wake   chan struct{}
	done   chan struct{}
	cancel context.CancelFunc

	mu            sync.Mutex // Keeps durable admission and acknowledgement counters in order.
	admissionMu   sync.RWMutex
	admissions    chan alertAdmission
	admissionDone chan struct{}
	sealOnce      sync.Once
	sealed        atomic.Bool

	pending atomic.Uint64
	success atomic.Uint64
	failure atomic.Uint64
}

func OpenAlertOutbox(path string, store AgentEventStorage) (*AlertOutbox, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA busy_timeout = 25"); err != nil {
		db.Close()
		return nil, err
	}
	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode = WAL").Scan(&journalMode); err != nil {
		db.Close()
		return nil, err
	}
	if journalMode != "wal" {
		db.Close()
		return nil, fmt.Errorf("alert outbox requires WAL journal mode, got %q", journalMode)
	}
	if _, err := db.Exec(`
		PRAGMA synchronous = FULL;
		CREATE TABLE IF NOT EXISTS pending_alerts (
			sequence INTEGER PRIMARY KEY,
			id TEXT NOT NULL UNIQUE,
			ready_at INTEGER NOT NULL,
			payload BLOB
		);
		CREATE INDEX IF NOT EXISTS idx_pending_alerts
			ON pending_alerts (ready_at, sequence) WHERE payload IS NOT NULL;
	`); err != nil {
		db.Close()
		return nil, err
	}
	var pending uint64
	if err := db.QueryRow("SELECT COUNT(*) FROM pending_alerts WHERE payload IS NOT NULL").Scan(&pending); err != nil {
		db.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	outbox := &AlertOutbox{
		db: db, store: store, wake: make(chan struct{}, 1), done: make(chan struct{}), cancel: cancel,
		admissions: make(chan alertAdmission, alertBufferSize), admissionDone: make(chan struct{}),
	}
	outbox.pending.Store(pending)
	go outbox.admit()
	go outbox.drain(ctx)
	return outbox, nil
}

func (q *AlertOutbox) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// submit takes ownership of the encoded record and applies backpressure when
// the admission buffer is full. The result is published only after the commit.
func (q *AlertOutbox) submit(record alertRecord, finish func(bool, error)) error {
	payload, err := json.Marshal(record)
	if err != nil {
		return err
	}
	q.admissionMu.RLock()
	defer q.admissionMu.RUnlock()
	if q.sealed.Load() {
		return errors.New("alert outbox is closed")
	}
	q.admissions <- alertAdmission{id: record.ID, payload: payload, finish: finish}
	return nil
}

func (q *AlertOutbox) admit() {
	defer func() {
		close(q.admissionDone)
		q.signal()
	}()
	for first := range q.admissions {
		batch := make([]alertAdmission, 1, alertBatchSize)
		batch[0] = first
		timer := time.NewTimer(alertBatchDelay)
	collect:
		for len(batch) < alertBatchSize {
			select {
			case next, ok := <-q.admissions:
				if !ok {
					break collect
				}
				batch = append(batch, next)
			case <-timer.C:
				break collect
			}
		}
		timer.Stop()
		accepted, err := q.commitAdmissions(batch)
		for i, admission := range batch {
			admission.finish(err == nil && accepted[i], err)
		}
	}
}

func (q *AlertOutbox) commitAdmissions(batch []alertAdmission) ([]bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	tx, err := q.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare("INSERT INTO pending_alerts (id, ready_at, payload) VALUES (?, ?, ?) ON CONFLICT(id) DO NOTHING")
	if err != nil {
		return nil, err
	}
	defer stmt.Close()
	readyAt := time.Now().UnixNano()
	accepted := make([]bool, len(batch))
	var count uint64
	for i, admission := range batch {
		result, err := stmt.Exec(admission.id, readyAt, admission.payload)
		if err != nil {
			return nil, err
		}
		inserted, err := result.RowsAffected()
		if err != nil {
			return nil, err
		}
		accepted[i] = inserted != 0
		count += uint64(inserted)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if count > 0 {
		q.pending.Add(count)
		q.signal()
	}
	return accepted, nil
}

// deliverNext returns zero for immediate work and a negative delay for an empty queue.
func (q *AlertOutbox) deliverNext(ctx context.Context) (time.Duration, error) {
	var sequence, readyAt int64
	var payload []byte
	err := q.db.QueryRowContext(ctx, `
		SELECT sequence, ready_at, payload FROM pending_alerts
		WHERE payload IS NOT NULL ORDER BY ready_at, sequence LIMIT 1
	`).Scan(&sequence, &readyAt, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return -1, nil
	}
	if err != nil {
		return 0, err
	}
	if delay := time.Until(time.Unix(0, readyAt)); delay > 0 {
		return delay, nil
	}

	var record alertRecord
	writeErr := json.Unmarshal(payload, &record)
	if writeErr == nil {
		writeErr = q.store.StoreAgentEventContext(ctx, record.AgentID, record.Data, record.Metadata, record.CreatedAt)
	}
	if writeErr != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		q.recordFailure(writeErr)
		// Defer only this row. Ordering by time keeps older eligible retries ahead of new arrivals.
		_, err := q.db.ExecContext(ctx, "UPDATE pending_alerts SET ready_at = ? WHERE sequence = ?", time.Now().Add(alertRetryDelay).UnixNano(), sequence)
		return 0, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	// Keep the accepted ID so a duplicate arriving after a restart is suppressed.
	// Release the payload once history commits.
	if _, err := q.db.ExecContext(ctx, "UPDATE pending_alerts SET payload = NULL WHERE sequence = ?", sequence); err != nil {
		return 0, err
	}
	q.pending.Add(^uint64(0))
	q.success.Add(1)
	return 0, nil
}

func (q *AlertOutbox) recordFailure(err error) {
	if q.failure.Add(1) == 1 {
		log.Printf("[AlertOutbox] Alert history write failed; pending alerts will be retried: %v", err)
	}
}

func (q *AlertOutbox) drain(ctx context.Context) {
	defer func() {
		<-q.admissionDone
		q.db.Close()
		close(q.done)
	}()
	for ctx.Err() == nil {
		delay, err := q.deliverNext(ctx)
		wake := q.wake
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			q.recordFailure(err)
			delay = alertRetryDelay
			wake = nil // An outbox database error needs a delay even when new alerts arrive.
		} else if delay == 0 {
			continue
		}
		select {
		case <-q.admissionDone:
			if q.pending.Load() == 0 {
				return
			}
		default:
		}
		var timer *time.Timer
		var retry <-chan time.Time
		if delay > 0 {
			timer = time.NewTimer(delay)
			retry = timer.C
		}
		select {
		case <-ctx.Done():
		case <-wake:
		case <-retry:
		}
		if timer != nil {
			timer.Stop()
		}
	}
}

// Close rejects new alerts and drains admitted ones until the caller's deadline.
// The worker closes the file after its in-flight operation returns.
func (q *AlertOutbox) Close(ctx context.Context) error {
	q.sealOnce.Do(func() {
		q.sealed.Store(true)
		go func() {
			q.admissionMu.Lock()
			defer q.admissionMu.Unlock()
			close(q.admissions)
		}()
	})
	select {
	case <-q.done:
	default:
		select {
		case <-q.done:
		case <-ctx.Done():
			q.cancel()
			return ctx.Err()
		}
	}
	q.cancel()
	if q.pending.Load() != 0 {
		return errors.New("alert drain stopped with pending alerts")
	}
	return nil
}

func (q *AlertOutbox) stats() PersistRuntimeStats {
	return PersistRuntimeStats{
		Available: !q.sealed.Load(),
		Pending:   q.pending.Load(),
		Success:   q.success.Load(),
		Failure:   q.failure.Load(),
	}
}
