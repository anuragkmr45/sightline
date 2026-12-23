// Run from application/relay with
// go test -count=3 -v ../../docs/verification/{relay_flow,pressure}_test.go
package verification_test

import (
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
	db      *relay.Database
	once    sync.Once
	entered chan struct{}
	resume  chan struct{}
}

func (s *heldStore) StoreAgentEvent(id string, data, meta map[string]any, at time.Time) error {
	s.once.Do(func() { close(s.entered); <-s.resume })
	return s.db.StoreAgentEvent(id, data, meta, at)
}

// This test checks accounting under a deliberate stall. A pass does not
// imply durable delivery. Inspect dropped and stored before drawing conclusions.
func TestStalledStoreAccounting(t *testing.T) {
	db, err := relay.NewDatabase(filepath.Join(t.TempDir(), "pressure.db"))
	check(t, err)
	defer db.Close()
	a, err := relay.NewAgentTable(db.DB).CreateAgent("PPE", "Inspect equipment", pool, []string{"gate"}, 1)
	check(t, err)
	s := &heldStore{db: db, entered: make(chan struct{}), resume: make(chan struct{})}
	release := sync.OnceFunc(func() { close(s.resume) })
	defer release()
	bus := cv.NewCVEventBus()
	registry := cv.NewCVWorkerRegistry(bus, nil)
	registry.SetDatabase(s)
	server := httptest.NewServer(http.HandlerFunc(registry.HandleWebSocket))
	defer server.Close()
	client := register(t, server.URL)
	const total = 300
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("violation-%03d", i)
		payload := map[string]any{
			"agent_id": a.ID, "service_id": "gate", "frame_id": id,
			"data":     map[string]any{"summary": "synthetic violation"},
			"metadata": map[string]any{"event_id": id, "agent_type": "ppe", "has_violations": true},
		}
		check(t, client.socket.WriteJSON(map[string]any{"type": "event", "data": payload}))
		if i == 0 {
			select {
			case <-s.entered:
			case <-time.After(3 * time.Second):
				t.Fatal("no write started")
			}
		}
	}
	await(t, "bus delivery", func() bool { return len(bus.GetWorkerEvents(0)) == total })
	release()
	await(t, "write accounting", func() bool {
		p := registry.GetPersistRuntimeStats()
		return p.Success+p.Failure+p.Dropped == total
	})
	var stored uint64
	check(t, db.QueryRow("SELECT COUNT(DISTINCT id) FROM agent_events WHERE agent_id = ?", a.ID).Scan(&stored))
	stats := registry.GetPersistRuntimeStats()
	if stored != stats.Success || stats.Failure != 0 {
		t.Fatalf("stored=%d stats=%+v", stored, stats)
	}
	t.Logf("received=%d stored=%d dropped=%d write_errors=%d", total, stored, stats.Dropped, stats.Failure)
}
