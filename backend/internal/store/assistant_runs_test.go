package store

import (
	"context"
	"testing"
	"time"
)

func TestAssistantRunInsertAndSpend(t *testing.T) {
	pool := openTestPool(t)
	ctx := context.Background()
	var acct, proj string
	if err := pool.QueryRow(ctx, `INSERT INTO accounts (email, password_hash) VALUES ('runs-'||gen_random_uuid()||'@test', 'x') RETURNING id`).Scan(&acct); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM accounts WHERE id = $1`, acct) })
	if err := pool.QueryRow(ctx, `INSERT INTO projects (name, source_uri, kicad_version, generator) VALUES ('runs','file:///dev/null','20241229','pcbnew') RETURNING id`).Scan(&proj); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM projects WHERE id = $1`, proj) })

	s := NewAssistantRunStore(pool)
	c := 0.25
	base := time.Now().Add(-time.Minute)
	if _, err := s.Insert(ctx, AssistantRun{AccountID: acct, ProjectID: proj, Kind: "analysis", Model: "m", StartedAt: base, TokensIn: 10, TokensOut: 5, ToolCalls: 1, Iterations: 1, CostUSD: &c, Outcome: "answered"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Insert(ctx, AssistantRun{AccountID: acct, ProjectID: proj, Kind: "analysis", Model: "unpriced", StartedAt: base, Outcome: "answered"}); err != nil {
		t.Fatal(err)
	}
	usd, unpriced, err := s.SpendSince(ctx, acct, base.Add(-time.Second))
	if err != nil || usd != 0.25 || unpriced != 1 {
		t.Fatalf("usd=%v unpriced=%d err=%v", usd, unpriced, err)
	}
	if usd, _, _ := s.SpendSince(ctx, acct, time.Now().Add(time.Hour)); usd != 0 {
		t.Fatalf("future window should be empty, got %v", usd)
	}
}
