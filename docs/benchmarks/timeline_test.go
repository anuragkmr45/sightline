// Run from application/relay with
// go test -v -count=3 -timeout=180s ../../docs/benchmarks/timeline_test.go
package benchmarks_test

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"sightline.local/application/relay"
)

// This is a warm, single-reader comparison. NOT INDEXED applies only to the
// control statement. The database and indexes are created by the relay.
func TestTimelineLookup(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("RELAY_DB_MAX_OPEN_CONNS", "1")
	db, err := relay.NewDatabase(filepath.Join(t.TempDir(), "timeline.db"))
	must(err)
	defer db.Close()
	const records, people, limit, warmups, samples = 20000, 100, 20, 10, 100
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < records; i++ {
		must(db.StorePersonSightingRecord(relay.PersonTimelineRecord{
			UserID: 1, GlobalPersonID: fmt.Sprintf("demo-%02d", i%people),
			ServiceID: fmt.Sprintf("camera-%d", (i/people)%4),
			EventID:   fmt.Sprintf("event-%05d", i), TrackID: i % people,
			ActivityBrief: "Synthetic shelf inspection", EventKind: "person_visit",
			CreatedAt: start.Add(time.Duration(i) * time.Second),
		}))
	}
	const person = "demo-42"
	const base = "SELECT id FROM person_sightings "
	const tail = "WHERE user_id=? AND global_person_id=? ORDER BY created_at DESC LIMIT ?"
	queries := []string{base + "NOT INDEXED " + tail, base + tail}
	args := []any{1, person, limit}
	for i, q := range queries {
		rows, err := db.Query("EXPLAIN QUERY PLAN "+q, args...)
		must(err)
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			must(rows.Scan(&id, &parent, &unused, &detail))
			plan = append(plan, detail)
		}
		must(rows.Err())
		must(rows.Close())
		t.Logf("plan %d: %s", i, strings.Join(plan, " | "))
		if i == 1 && !strings.Contains(strings.Join(plan, " "), "idx_person_sightings_global_created") {
			t.Fatal("query plan changed, re-evaluate the comparison")
		}
	}
	lookup := func(mode int) []string {
		ids := make([]string, 0, limit)
		if mode == 2 {
			rows, err := db.QueryPersonTimeline(1, relay.PersonTimelineFilter{GlobalPersonID: person, Limit: limit})
			must(err)
			for _, r := range rows {
				ids = append(ids, r.ID)
			}
		} else {
			rows, err := db.Query(queries[mode], args...)
			must(err)
			for rows.Next() {
				var id string
				must(rows.Scan(&id))
				ids = append(ids, id)
			}
			must(rows.Err())
			must(rows.Close())
		}
		return ids
	}
	var reference []string
	var times [3][]int64
	for j := 0; j < warmups+samples; j++ {
		// Alternate the first narrow query to limit ordering bias.
		for _, mode := range []int{j % 2, 1 - j%2, 2} {
			then := time.Now()
			ids := lookup(mode)
			ns := time.Since(then).Nanoseconds()
			if reference == nil {
				reference = ids
			}
			if len(ids) != limit || !slices.Equal(ids, reference) {
				t.Fatal("ordered IDs differ")
			}
			if j >= warmups {
				times[mode] = append(times[mode], ns)
			}
		}
	}
	for i, name := range []string{"scan_ids", "indexed_ids", "relay_full"} {
		v := times[i]
		slices.Sort(v)
		quantile := func(p float64) int64 { return v[int(math.Ceil(p*float64(len(v))))-1] }
		t.Logf("%s n=%d p50_ns=%d p95_ns=%d", name, len(v), quantile(.50), quantile(.95))
	}
}
