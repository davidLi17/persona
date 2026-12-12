package tooltelemetry

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/db"
)

type dailyRow struct {
	Day             string                            `json:"day"`
	Kind            assistantwire.CapabilityUsageKind `json:"kind"`
	Name            string                            `json:"name"`
	CallsTotal      int64                             `json:"calls_total"`
	CallsError      int64                             `json:"calls_error"`
	TotalDurationMS int64                             `json:"total_duration_ms"`
	LastUsedAt      time.Time                         `json:"last_used_at"`
}

const upsertDaily = `
INSERT INTO capability_usage_daily (
    manager_id, day, kind, name, calls_total, calls_error, total_duration_ms, last_used_at
)
SELECT $1, day, kind, name, calls_total, calls_error, total_duration_ms, last_used_at
FROM jsonb_to_recordset($2::jsonb) AS batch (
    day date, kind text, name text, calls_total bigint, calls_error bigint, total_duration_ms bigint, last_used_at timestamptz
)
ORDER BY day, kind, name
ON CONFLICT (manager_id, day, kind, name) DO UPDATE SET
    calls_total = capability_usage_daily.calls_total + excluded.calls_total,
    calls_error = capability_usage_daily.calls_error + excluded.calls_error,
    total_duration_ms = capability_usage_daily.total_duration_ms + excluded.total_duration_ms,
    last_used_at = greatest(capability_usage_daily.last_used_at, excluded.last_used_at)`

func (c *Component) flush(closing bool) {
	c.writer.Lock()
	defer c.writer.Unlock()
	c.mu.Lock()
	pending := c.pending
	c.closed = c.closed || closing
	c.pending = nil
	c.mu.Unlock()
	if len(pending) == 0 {
		return
	}
	store := c.database()
	if store == nil {
		c.logf("capability telemetry: dropped %d buckets: database unavailable", len(pending))
		return
	}
	rows := make([]dailyRow, 0, len(pending))
	for key, row := range pending {
		row.Day, row.Kind, row.Name = key.day.Format(time.DateOnly), key.kind, key.name
		rows = append(rows, row)
	}
	ctx, cancel := context.WithTimeout(db.Background(context.Background()), flushTimeout)
	defer cancel()
	raw, err := json.Marshal(rows)
	if err == nil {
		err = store.Transaction(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, upsertDaily, c.managerID, raw)
			return err
		})
	}
	if err != nil {
		// Retrying an uncertain commit could add the same counters twice.
		c.logf("capability telemetry: flush %d buckets: %v", len(rows), err)
	}
}

// WeeklyUsage overlays completed calls on the current inventory, including tools with no calls.
func (c *Component) WeeklyUsage(ctx context.Context, inventory []assistantwire.CapabilityUsageEntry) (assistantwire.CapabilityUsage, error) {
	report := assistantwire.CapabilityUsage{Window: "7d", Items: []assistantwire.CapabilityUsageEntry{}}
	store := c.database()
	if store == nil {
		return report, errors.New("capability usage database unavailable")
	}
	c.flush(false)
	entries := make(map[bucketKey]assistantwire.CapabilityUsageEntry)
	for _, entry := range inventory {
		entries[bucketKey{kind: entry.Kind, name: entry.Name}] = entry
	}
	today := time.Now().UTC()
	err := store.Transaction(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT kind, name, sum(calls_total)::bigint, sum(calls_error)::bigint,
            sum(total_duration_ms)::float8 / sum(calls_total), max(last_used_at)
            FROM capability_usage_daily WHERE manager_id = $1 AND day BETWEEN $2::text::date AND $3::text::date
            GROUP BY kind, name`, c.managerID, today.AddDate(0, 0, -6).Format(time.DateOnly), today.Format(time.DateOnly))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var entry assistantwire.CapabilityUsageEntry
			if err := rows.Scan(&entry.Kind, &entry.Name, &entry.CallsTotal, &entry.CallsError, &entry.AvgDurationMS, &entry.LastUsedAt); err != nil {
				return err
			}
			entries[bucketKey{kind: entry.Kind, name: entry.Name}] = entry
		}
		return rows.Err()
	})
	if err != nil {
		return report, err
	}
	for _, entry := range entries {
		report.Items = append(report.Items, entry)
	}
	slices.SortFunc(report.Items, func(a, b assistantwire.CapabilityUsageEntry) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(b.CallsTotal, a.CallsTotal), cmp.Compare(a.Name, b.Name))
	})
	return report, nil
}
