package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
)

// FieldDiff models one (entity, field, before, after) row.
type FieldDiff struct {
	Field  string
	Before any
	After  any
}

// Event is the common header for audit rows. Emitted once per call;
// diffs are expanded into multiple INSERTs sharing the same request_id.
type Event struct {
	Action        string
	Entity        string
	EntityID      string
	ActorID       int64
	ActorUser     string
	InstitutionID int64
	RequestID     string
	SourceIP      string
	Metadata      map[string]any
}

// Recorder persists audit entries. Diffs can be precomputed or derived
// from Diff(before, after).
type Recorder struct {
	DB *sql.DB
}

func New(db *sql.DB) *Recorder { return &Recorder{DB: db} }

// Record inserts one header row plus one row per field diff. If diffs is
// empty, a single header row is written with field=NULL.
func (r *Recorder) Record(ctx context.Context, ev Event, diffs []FieldDiff) error {
	meta, err := marshalOrNil(ev.Metadata)
	if err != nil {
		return err
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	insert := `
        INSERT INTO audit_events
            (actor_id, actor_user, action, entity, entity_id, field,
             before_val, after_val, institution_id, request_id, source_ip, metadata)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	if len(diffs) == 0 {
		if _, err := tx.ExecContext(ctx, insert,
			nullInt(ev.ActorID), nullStr(ev.ActorUser),
			ev.Action, ev.Entity, nullStr(ev.EntityID),
			nil, nil, nil,
			nullInt(ev.InstitutionID), nullStr(ev.RequestID), nullStr(ev.SourceIP),
			meta,
		); err != nil {
			return err
		}
	} else {
		for _, d := range diffs {
			before, err := stringify(d.Before)
			if err != nil {
				return err
			}
			after, err := stringify(d.After)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, insert,
				nullInt(ev.ActorID), nullStr(ev.ActorUser),
				ev.Action, ev.Entity, nullStr(ev.EntityID), d.Field,
				before, after,
				nullInt(ev.InstitutionID), nullStr(ev.RequestID), nullStr(ev.SourceIP),
				meta,
			); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Diff computes per-field diffs between two flat maps. Non-matching keys are
// ignored (caller selects the audited field set by choosing the maps).
func Diff(before, after map[string]any) []FieldDiff {
	var out []FieldDiff
	for k, a := range after {
		b, ok := before[k]
		if !ok || !reflect.DeepEqual(a, b) {
			out = append(out, FieldDiff{Field: k, Before: b, After: a})
		}
	}
	for k, b := range before {
		if _, ok := after[k]; !ok {
			out = append(out, FieldDiff{Field: k, Before: b, After: nil})
		}
	}
	return out
}

func marshalOrNil(m map[string]any) (any, error) {
	if len(m) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return string(raw), nil
}

func stringify(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	switch x := v.(type) {
	case string:
		return x, nil
	case []byte:
		return string(x), nil
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("audit: marshal value: %w", err)
		}
		return string(raw), nil
	}
}

func nullInt(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func nullStr(v string) any {
	if v == "" {
		return nil
	}
	return v
}
