// Run from application/relay with
// go test -count=1 -v ../../docs/verification/relay_flow_test.go
//
// This case study uses the relay's real worker protocol and a temporary SQLite
// database. The two clients stand in for inference adapters. No models are run.
package verification_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"sightline.local/application/relay"
	"sightline.local/application/relay/cv"
)

const pool = "sightline/ppe_detection"

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func await(t *testing.T, description string, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ready() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", description)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type peer struct {
	socket *websocket.Conn
	key    string
	count  int
}

func register(t *testing.T, base string) *peer {
	t.Helper()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(base, "http")+"/worker/connect", nil)
	check(t, err)
	t.Cleanup(func() { ws.Close() })
	check(t, ws.WriteJSON(map[string]any{"type": "register", "data": cv.RegisterMessage{WorkerID: pool}}))
	var reply struct {
		Type string
		Data struct{ Key string }
	}
	check(t, ws.SetReadDeadline(time.Now().Add(5*time.Second)))
	check(t, ws.ReadJSON(&reply))
	if reply.Type != "registered" || reply.Data.Key == "" {
		t.Fatal("worker registration failed")
	}
	return &peer{socket: ws, key: reply.Data.Key}
}

func TestRelayFlow(t *testing.T) {
	db, err := relay.NewDatabase(filepath.Join(t.TempDir(), "flow.db"))
	check(t, err)
	defer db.Close()
	cameras := []string{"aisle", "gate", "packing", "dock"}
	table := relay.NewAgentTable(db.DB)
	agent, err := table.CreateAgent("PPE", "Check protective equipment", pool, cameras, 1)
	check(t, err)
	agents := relay.NewAgentRegistry()
	check(t, agents.LoadFromDatabase(table))
	bus := cv.NewCVEventBus()
	workers := cv.NewCVWorkerRegistry(bus, nil)
	store := cv.NewStorageManager("", workers)
	workers.SetAgentRegistry(agents)
	workers.SetStorageManager(store)
	outbox, err := cv.OpenAlertOutbox(filepath.Join(t.TempDir(), "alerts.db"), db)
	check(t, err)
	workers.SetAlertOutbox(outbox)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		check(t, workers.DrainAlerts(ctx))
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("/worker/connect", workers.HandleWebSocket)
	mux.HandleFunc("/worker/frames/", store.HandleFrameDownload)
	server := httptest.NewServer(mux)
	defer server.Close()
	client := server.Client()
	client.Timeout = 5 * time.Second
	a, b := register(t, server.URL), register(t, server.URL)

	// Each round delivers one batch per camera. The caller chooses the alert
	// labels, so the result measures routing and storage, never model quality.
	expected := map[string]string{}
	sent := 0
	runRound := func(round int, peers ...*peer) {
		t.Helper()
		var frame bytes.Buffer
		check(t, jpeg.Encode(&frame, image.NewGray(image.Rect(0, 0, 16+round, 16)), nil))
		pending := map[string]string{}
		for _, camera := range cameras {
			id := fmt.Sprintf("%s-%02d", camera, round)
			pending[id] = camera
			check(t, store.RegisterFrameData(id, camera, frame.Bytes(), time.Now()))
			bus.EmitFrameBatchEvent(&cv.FrameBatchEvent{ServiceID: camera, Frames: []string{id}})
			sent++
		}
		for i := range cameras {
			// A complete round splits evenly. Arrival order can vary by camera.
			p := peers[i%len(peers)]
			var msg struct {
				Type string
				Data cv.FrameBatchEvent
			}
			check(t, p.socket.SetReadDeadline(time.Now().Add(5*time.Second)))
			check(t, p.socket.ReadJSON(&msg))
			batch := msg.Data
			if msg.Type != "frame_batch" || len(batch.Frames) != 1 || len(batch.Agents) != 1 || batch.Agents[0].ID != agent.ID {
				t.Fatalf("unexpected assignment: %+v", msg)
			}
			id := batch.Frames[0]
			if camera, ok := pending[id]; !ok || camera != batch.ServiceID {
				t.Fatalf("unexpected or duplicate delivery: %s on %s", id, batch.ServiceID)
			}
			delete(pending, id)
			req, err := http.NewRequest(http.MethodGet, server.URL+"/worker/frames/"+id, nil)
			check(t, err)
			req.Header.Set("X-Worker-Key", p.key)
			res, err := client.Do(req)
			check(t, err)
			data, err := io.ReadAll(res.Body)
			res.Body.Close()
			check(t, err)
			if res.StatusCode != http.StatusOK || !bytes.Equal(data, frame.Bytes()) {
				t.Fatalf("frame mismatch for %s (HTTP %d)", id, res.StatusCode)
			}
			p.count++
			meta := map[string]any{"event_id": id, "bboxes": []any{map[string]any{"label": "person"}}}
			if round%5 == 0 {
				meta["has_violations"] = true
				expected[id] = batch.ServiceID
			}
			check(t, p.socket.WriteJSON(map[string]any{"type": "event", "data": map[string]any{
				"agent_id": agent.ID, "service_id": batch.ServiceID, "frame_id": id,
				"data": map[string]any{"summary": "synthetic result"}, "metadata": meta,
			}}))
		}
		await(t, "all worker results", func() bool { return len(bus.GetWorkerEvents(0)) == sent })
	}
	for round := 1; round <= 8; round++ {
		runRound(round, a, b)
	}
	if a.count != 16 || b.count != 16 {
		t.Fatalf("unexpected split %d/%d", a.count, b.count)
	}
	t.Logf("Two connected clients: A=%d B=%d", a.count, b.count)
	check(t, b.socket.Close())
	await(t, "pool membership update", func() bool { return workers.GetWorkerRuntimeStats()[pool].ConnectedWorkers == 1 })
	runRound(9, a)
	runRound(10, a)
	if a.count != 24 {
		t.Fatalf("unexpected delivery count after disconnect: %d", a.count)
	}
	await(t, "alert writes", func() bool { return workers.GetPersistRuntimeStats().Success >= uint64(len(expected)) })
	stats := workers.GetPersistRuntimeStats()
	rows, err := db.GetAgentEvents(agent.ID, 100)
	check(t, err)
	if len(rows) != 8 || stats.Success != 8 || stats.Failure != 0 || stats.Dropped != 0 {
		t.Fatalf("unexpected persistence: rows=%d stats=%+v", len(rows), stats)
	}
	for _, row := range rows {
		if camera, ok := expected[row.ID]; !ok || row.Metadata["service_id"] != camera || row.Metadata["frame_id"] != row.ID {
			t.Fatalf("stored event did not match a flagged frame: %s", row.ID)
		}
		delete(expected, row.ID)
	}
	t.Logf("After B disconnected: A received %d more batches", a.count-16)
	t.Logf("Verified JPEG fetches=%d results=%d stored alerts=%d write failures=%d write queue drops=%d",
		a.count+b.count, len(bus.GetWorkerEvents(0)), len(rows), stats.Failure, stats.Dropped)
}
