// Run from application/relay after building the dashboard. See docs/demo-images.md.
// This starts only the loopback dashboard API with a disposable database.
package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"sightline.local/application/relay"
	"sightline.local/application/relay/cv"
)

const addr = "127.0.0.1:18702"

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	password := os.Getenv("SIGHTLINE_DEMO_PASSWORD")
	if len(password) < 12 || len(password) > 72 {
		return fmt.Errorf("choose a temporary password of 12 to 72 bytes")
	}
	dist, err := filepath.Abs("../app/dist")
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dist, "index.html")); err != nil {
		return fmt.Errorf("build the dashboard first: %w", err)
	}
	// The application API binds asynchronously. Refuse to start over an existing service.
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	ln.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir, err := os.MkdirTemp("", "sightline-demo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	// Do not inherit a deployment's data paths, secrets or process settings.
	os.Clearenv()
	for k, v := range map[string]string{
		"APP_DIR": dir, "FRONTEND_DIST_DIR": dist, "API_PORT": "18702", "RELAY_PORT": "19702",
		"JWT_SECRET": rand.Text(), "WORKER_SECRET": rand.Text(), "DASHBOARD_URL": "http://" + addr,
		"FRAME_INTERVAL_SECONDS": "0.2", "AUTO_REQUEST_REALTIME_STREAM": "false",
		"PROCESS_CLEANUP_STALE_WORKERS_ON_START": "false", "PROCESS_AUTO_START_ENGINE": "false",
		"TIMELINE_BACKFILL_ON_START": "0", "RAG_AUTO_INDEX_DOCS": "0",
	} {
		if err := os.Setenv(k, v); err != nil {
			return err
		}
	}
	cfg, err := relay.LoadConfig()
	if err != nil {
		return err
	}
	r := relay.NewRelay()
	defer r.GetDB().Close()
	defer r.Shutdown()
	if err := seed(r, cfg, password); err != nil {
		return err
	}
	srv, err := relay.StartHTTPAPIServer(r, addr, cfg)
	if err != nil {
		return err
	}
	defer srv.Close()
	log.Printf("Demo at http://%s for 15 minutes. Press Ctrl+C to stop.", addr)
	select {
	case <-ctx.Done():
	case <-time.After(15 * time.Minute):
	}
	return nil
}

func seed(r *relay.Relay, cfg *relay.Config, password string) error {
	db := r.GetDB()
	user, err := relay.NewAuthStore(db.DB).Register("demo@example.invalid", password, "Warehouse Demo", "warehouse")
	if err != nil {
		return err
	}
	table := relay.NewCameraTable(db.DB)
	cameras := []string{"Warehouse aisle", "Receiving bay"}
	shots := []string{"warehouse-aisle.jpg", "receiving-bay.jpg"}
	sm := cv.NewSnapshotManager(filepath.Join(cfg.StorageDir, "snapshots"))
	var ids, paths []string
	for i, name := range cameras {
		cam, err := table.CreateCamera(name, "rtsp", "sample.invalid", 8554, fmt.Sprintf("/sample%d", i), "", "", user.ID)
		if err != nil {
			return err
		}
		jpg, err := os.ReadFile(filepath.Join(cfg.FrontendDistDir, "marketing", "shots", shots[i]))
		if err != nil {
			return err
		}
		path, err := sm.SaveSnapshot(jpg)
		if err != nil {
			return err
		}
		ids = append(ids, cam.ID)
		paths = append(paths, path)
	}
	agents := relay.NewAgentTable(db.DB)
	ppe, err := agents.CreateAgent("Protective equipment", "Check for hard hats and safety vests.", "sightline/ppe_detection", ids, user.ID)
	if err != nil {
		return err
	}
	visitor, err := agents.CreateAgent("Receiving area", "Log visits to the loading area.", "sightline/person_detection", ids[1:], user.ID)
	if err != nil {
		return err
	}
	now := time.Now().Truncate(time.Minute)
	for j := 0; j < 4; j++ {
		i := j % 2
		at := now.Add(-time.Duration(3+2*j) * time.Minute)
		brief := []string{"Hard hat missing in the warehouse aisle", "Worker handling a carton at the receiving bay"}[i]
		hint := []string{"Two people are visible between the storage racks.", "One person is visible beside the loading door."}[i]
		agent, kind, typ, severity := visitor.ID, "person_visit", "person", "medium"
		labels := []string{}
		boxes := []any{map[string]any{"label": "person", "confidence": 0.93}}
		if i == 0 {
			agent, kind, typ, severity = ppe.ID, "ppe_violation", "ppe", "high"
			labels = []string{"no_hardhat"}
			boxes = []any{map[string]any{"label": "no_hardhat", "confidence": 0.89}, map[string]any{"label": "person", "confidence": 0.96}}
		}
		event := fmt.Sprintf("demo-%d", j)
		data := map[string]any{
			"summary": hint, "event_brief": brief, "event_kind": kind, "violation_count": len(labels),
			"person_count": 2 - i, "violation_labels": labels, "has_violations": len(labels) > 0, "severity": severity,
		}
		meta := map[string]any{
			"event_id": event, "camera_name": cameras[i], "service_id": ids[i], "frame_id": event,
			"agent_type": typ, "severity": severity, "snapshot_path": paths[i], "event_kind": kind,
			"has_violations": len(labels) > 0, "activity_brief": brief, "bboxes": boxes,
		}
		if err := db.StoreAgentEvent(agent, data, meta, at); err != nil {
			return err
		}
		err := db.StorePersonSightingRecord(relay.PersonTimelineRecord{
			UserID: user.ID, GlobalPersonID: "unknown:14", PersonName: "Operator 14", IdentitySource: "body",
			IdentityConfidence: 0.84, ServiceID: ids[i], CameraName: cameras[i], EventID: event, TrackID: 12 + i,
			SnapshotPath: paths[i], ActivityBrief: brief, Severity: severity, EventKind: kind, CreatedAt: at,
		})
		if err != nil {
			return err
		}
	}
	return nil
}
