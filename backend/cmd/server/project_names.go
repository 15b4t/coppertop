package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// copySuffixRE matches the trailing markers this package itself appends to
// auto-generated names -- " (copy)", " (copy 3)" and " (2)" -- so that
// duplicating a copy yields "X (copy 2)" rather than "X (copy) (copy)".
var copySuffixRE = regexp.MustCompile(`(?: \(copy(?: \d+)?\)| \(\d+\))+$`)

// uniqueName returns the first of candidate(1), candidate(2), ... that is
// not already in taken, with candidate(1) being the bare, unnumbered name.
// Comparison is case-insensitive, like a file manager's "New folder".
func uniqueName(taken map[string]bool, candidate func(n int) string) string {
	for n := 1; ; n++ {
		name := candidate(n)
		if !taken[strings.ToLower(name)] {
			return name
		}
	}
}

// numberedName is "base", then "base (1)", "base (2)", ... -- how a new
// untitled project is named when one already exists.
func numberedName(base string) func(int) string {
	return func(n int) string {
		if n == 1 {
			return base
		}
		return fmt.Sprintf("%s (%d)", base, n-1)
	}
}

// copyName is "base (copy)", then "base (copy 2)", ... after stripping any
// copy/number suffix off base.
func copyName(base string) func(int) string {
	root := strings.TrimSpace(copySuffixRE.ReplaceAllString(base, ""))
	return func(n int) string {
		if n == 1 {
			return root + " (copy)"
		}
		return fmt.Sprintf("%s (copy %d)", root, n)
	}
}

// accountProjectNames returns the lowercase names of every project (archived
// included, so an archived "Untitled Project" still reserves its name) owned
// by accountID.
func accountProjectNames(ctx context.Context, pool *pgxpool.Pool, accountID string) (map[string]bool, error) {
	rows, err := pool.Query(ctx, `SELECT name FROM projects WHERE account_id = $1`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	taken := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		taken[strings.ToLower(name)] = true
	}
	return taken, rows.Err()
}
