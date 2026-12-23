package relay

import (
	"path/filepath"
	"testing"
)

func TestStoredWorkerIDs(t *testing.T) {
	db, err := NewDatabase(filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	table := NewAgentTable(db.DB)
	want := make(map[string]string)
	for saved, current := range map[string]string{
		legacyWorkerPrefix + "ppe_detection":         "sightline/ppe_detection",
		legacyWorkerPrefix + "object_detection":      "sightline/person_detection",
		legacyWorkerPrefix + "vlm":                   "sightline/vlm",
		legacyWorkerPrefix + "custom_detection/test": "sightline/custom_detection/test",
		legacyWorkerPrefix + "other":                 legacyWorkerPrefix + "other",
		"external/vlm":                               "external/vlm",
		"sightline/vlm":                              "sightline/vlm",
	} {
		agent, err := table.CreateAgent("test", "watch", saved, []string{"cam-1"}, 1)
		if err != nil {
			t.Fatal(err)
		}
		if agent.WorkerID != current {
			t.Errorf("read %q as %q, want %q", saved, agent.WorkerID, current)
		}
		want[agent.ID] = current
	}
	agents, err := table.GetAgentsByUser(1)
	if err != nil {
		t.Fatal(err)
	}
	registry := NewAgentRegistry()
	if err := registry.LoadFromDatabase(table); err != nil {
		t.Fatal(err)
	}
	if len(agents) != len(want) || len(registry.GetAgentsForService("cam-1")) != len(want) {
		t.Fatal("lost agent assignments")
	}
	for _, agent := range agents {
		info := registry.GetAgentByID(agent.ID)
		if info == nil || info.WorkerID != want[agent.ID] || agent.WorkerID != want[agent.ID] {
			t.Errorf("inconsistent worker ID for agent %s, want %q", agent.ID, want[agent.ID])
		}
	}
}
