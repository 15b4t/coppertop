package store

import (
	"context"
	"encoding/json"
	"testing"
)

// testCommandLog mirrors testRevisionStore's shape: a fresh project row
// plus a CommandLog bound to it, cleaned up automatically.
func testCommandLog(t *testing.T) (*CommandLog, string) {
	t.Helper()
	pool := openTestPool(t)

	var projectID string
	err := pool.QueryRow(context.Background(), `
		INSERT INTO projects (name, source_uri, kicad_version, generator)
		VALUES ('commandlog-test', 'file:///dev/null', '20241229', 'pcbnew')
		RETURNING id
	`).Scan(&projectID)
	if err != nil {
		t.Fatalf("insert test project: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
	})

	return NewCommandLog(pool), projectID
}

func appendTestCommand(t *testing.T, cl *CommandLog, projectID string, seq uint64, action string, docVersion uint64, paramsLen int) uint64 {
	t.Helper()
	params, err := json.Marshal(map[string]string{"pad": stringOfLen(paramsLen)})
	if err != nil {
		t.Fatalf("marshal params: %v", err)
	}
	id, err := cl.Append(context.Background(), projectID, seq, action, "", params, docVersion)
	if err != nil {
		t.Fatalf("Append: %v", err)
	}
	return id
}

func stringOfLen(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = 'x'
	}
	return string(b)
}

func TestSumParamsBytesSinceZero(t *testing.T) {
	cl, projectID := testCommandLog(t)
	total, err := cl.SumParamsBytesSince(context.Background(), projectID, 0)
	if err != nil {
		t.Fatalf("SumParamsBytesSince: %v", err)
	}
	if total != 0 {
		t.Errorf("total = %d, want 0 for a project with no commands", total)
	}
}

func TestSumParamsBytesSinceCountsOnlyAfterCommandID(t *testing.T) {
	cl, projectID := testCommandLog(t)
	id1 := appendTestCommand(t, cl, projectID, 1, "MOVE_COMPONENT", 1, 100)
	appendTestCommand(t, cl, projectID, 2, "MOVE_COMPONENT", 2, 200)
	appendTestCommand(t, cl, projectID, 3, "MOVE_COMPONENT", 3, 300)

	totalAll, err := cl.SumParamsBytesSince(context.Background(), projectID, 0)
	if err != nil {
		t.Fatalf("SumParamsBytesSince(0): %v", err)
	}
	totalAfterFirst, err := cl.SumParamsBytesSince(context.Background(), projectID, id1)
	if err != nil {
		t.Fatalf("SumParamsBytesSince(id1): %v", err)
	}
	if totalAfterFirst >= totalAll {
		t.Errorf("totalAfterFirst = %d, want strictly less than totalAll = %d (should exclude command 1's bytes)", totalAfterFirst, totalAll)
	}
	if totalAfterFirst <= 0 {
		t.Errorf("totalAfterFirst = %d, want > 0 (commands 2 and 3 still counted)", totalAfterFirst)
	}
}

func TestFetchBetweenExcludesAtOrBelowSinceDocVersion(t *testing.T) {
	cl, projectID := testCommandLog(t)
	appendTestCommand(t, cl, projectID, 1, "MOVE_COMPONENT", 1, 10)
	appendTestCommand(t, cl, projectID, 2, "MOVE_COMPONENT", 2, 10)
	appendTestCommand(t, cl, projectID, 3, "MOVE_COMPONENT", 3, 10)

	got, err := cl.FetchBetween(context.Background(), projectID, 1, 3)
	if err != nil {
		t.Fatalf("FetchBetween: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2 (doc_version 2 and 3)", len(got))
	}
	if got[0].DocVersion != 2 || got[1].DocVersion != 3 {
		t.Errorf("got doc_versions = [%d, %d], want [2, 3]", got[0].DocVersion, got[1].DocVersion)
	}
}

func TestFetchBetweenWithZeroSinceMatchesFetchUpTo(t *testing.T) {
	cl, projectID := testCommandLog(t)
	appendTestCommand(t, cl, projectID, 1, "MOVE_COMPONENT", 1, 10)
	appendTestCommand(t, cl, projectID, 2, "MOVE_COMPONENT", 2, 10)

	viaFetchUpTo, err := cl.FetchUpTo(context.Background(), projectID, 2)
	if err != nil {
		t.Fatalf("FetchUpTo: %v", err)
	}
	viaFetchBetween, err := cl.FetchBetween(context.Background(), projectID, 0, 2)
	if err != nil {
		t.Fatalf("FetchBetween: %v", err)
	}
	if len(viaFetchUpTo) != len(viaFetchBetween) {
		t.Fatalf("len mismatch: FetchUpTo=%d FetchBetween=%d", len(viaFetchUpTo), len(viaFetchBetween))
	}
	for i := range viaFetchUpTo {
		if viaFetchUpTo[i].CommandID != viaFetchBetween[i].CommandID {
			t.Errorf("row %d: CommandID mismatch %d vs %d", i, viaFetchUpTo[i].CommandID, viaFetchBetween[i].CommandID)
		}
	}
}

func TestPruneBelowDeletesOnlyOlderRows(t *testing.T) {
	cl, projectID := testCommandLog(t)
	appendTestCommand(t, cl, projectID, 1, "MOVE_COMPONENT", 1, 10)
	appendTestCommand(t, cl, projectID, 2, "MOVE_COMPONENT", 2, 10)
	id3 := appendTestCommand(t, cl, projectID, 3, "MOVE_COMPONENT", 3, 10)
	appendTestCommand(t, cl, projectID, 4, "MOVE_COMPONENT", 4, 10)

	deleted, err := cl.PruneBelow(context.Background(), projectID, id3, 5000)
	if err != nil {
		t.Fatalf("PruneBelow: %v", err)
	}
	if deleted != 2 {
		t.Errorf("deleted = %d, want 2 (commands 1 and 2)", deleted)
	}

	remaining, err := cl.Fetch(context.Background(), projectID)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(remaining) != 2 {
		t.Fatalf("len(remaining) = %d, want 2", len(remaining))
	}
	for _, r := range remaining {
		if r.CommandID < id3 {
			t.Errorf("remaining row with CommandID %d < floor %d -- PruneBelow deleted too little or left a stray row", r.CommandID, id3)
		}
	}
}

func TestPruneBelowRespectsSmallBatchSize(t *testing.T) {
	cl, projectID := testCommandLog(t)
	var lastID uint64
	for i := uint64(1); i <= 10; i++ {
		lastID = appendTestCommand(t, cl, projectID, i, "MOVE_COMPONENT", i, 10)
	}
	// Floor is one past the last command, so everything should be prunable;
	// force several small batches (batchSize=3) to exercise the looping
	// logic rather than a single batch that happens to cover everything.
	deleted, err := cl.PruneBelow(context.Background(), projectID, lastID+1, 3)
	if err != nil {
		t.Fatalf("PruneBelow: %v", err)
	}
	if deleted != 10 {
		t.Errorf("deleted = %d, want 10", deleted)
	}
	remaining, err := cl.Fetch(context.Background(), projectID)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(remaining) != 0 {
		t.Errorf("len(remaining) = %d, want 0", len(remaining))
	}
}

func TestPruneBelowNoRowsToDelete(t *testing.T) {
	cl, projectID := testCommandLog(t)
	appendTestCommand(t, cl, projectID, 1, "MOVE_COMPONENT", 1, 10)

	deleted, err := cl.PruneBelow(context.Background(), projectID, 0, 5000)
	if err != nil {
		t.Fatalf("PruneBelow: %v", err)
	}
	if deleted != 0 {
		t.Errorf("deleted = %d, want 0 (floor of 0 excludes everything, since command_id starts at 1)", deleted)
	}
}
