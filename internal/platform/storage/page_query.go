package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/paging"
)

// pageQuery is a list statement assembled from the filters a call sets. It reads one window of ids and the count of
// every match, and the caller fetches those rows by id through sqlc, so the column mapping stays generated.
// hand-written: sqlc cannot express a WHERE clause whose conditions are optional.
type pageQuery struct {
	from string
	// fromArgs bind the placeholders in from, which come before every condition's.
	fromArgs []any
	// countFrom, when set, is what the count reads in place of from, with countFromArgs: the same rows without the cost
	// of ordering them.
	countFrom     string
	countFromArgs []any
	id            string
	order         string
	conds         []string
	args          []any
	// uncounted skips the count, for a caller that reads it another way; page then reports a total of 0.
	uncounted bool
}

// where adds a condition the rows must meet, with the values its placeholders bind in order.
func (q *pageQuery) where(cond string, args ...any) {
	q.conds = append(q.conds, cond)
	q.args = append(q.args, args...)
}

func (q *pageQuery) clause() string {
	if len(q.conds) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(q.conds, " AND ")
}

// page reads the ids of window w in order, and how many rows match in all.
func (q *pageQuery) page(ctx context.Context, db *sql.DB, w paging.Window) (ids []string, total int, err error) {
	if w == paging.Everything {
		ids, err = q.every(ctx, db)
		return ids, len(ids), err
	}
	if !q.uncounted {
		if total, err = q.count(ctx, db); err != nil {
			return nil, 0, err
		}
		if total <= w.Offset {
			return []string{}, total, nil
		}
	}
	stmt, args := q.window(w)
	rows, err := db.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() {
		err = errors.Join(err, rows.Close())
	}()
	ids = make([]string, 0, min(w.Limit, paging.MaxLimit))
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, 0, fmt.Errorf("scan id: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, total, rows.Err()
}

// every reads the ids of all the rows that match, in order, as one row.
func (q *pageQuery) every(ctx context.Context, db *sql.DB) ([]string, error) {
	var list string
	err := db.QueryRowContext(ctx, "SELECT json_group_array("+q.id+" ORDER BY "+q.order+") FROM "+q.from+q.clause(), append(slices.Clip(q.fromArgs), q.args...)...).Scan(&list)
	if err != nil {
		return nil, err
	}
	var ids []string
	err = json.Unmarshal([]byte(list), &ids)
	return ids, err
}

// count is how many rows match in all.
func (q *pageQuery) count(ctx context.Context, db *sql.DB) (total int, err error) {
	countFrom, countArgs := q.from, append(slices.Clip(q.fromArgs), q.args...)
	if q.countFrom != "" {
		countFrom, countArgs = q.countFrom, append(slices.Clip(q.countFromArgs), q.args...)
	}
	err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+countFrom+q.clause(), countArgs...).Scan(&total)
	return total, err
}

// window is the statement that reads window w's ids in order, with its arguments.
func (q *pageQuery) window(w paging.Window) (string, []any) {
	args := append(slices.Clip(q.fromArgs), q.args...)
	return "SELECT " + q.id + " FROM " + q.from + q.clause() + " ORDER BY " + q.order + " LIMIT ? OFFSET ?", append(args, w.Limit, w.Offset)
}

// inOrder returns items in the order of ids, the order a page query read them in; a fetch by id comes back unordered.
func inOrder[T any](ids []string, items []T, id func(T) string) []T {
	byID := make(map[string]T, len(items))
	for _, item := range items {
		byID[id(item)] = item
	}
	out := make([]T, 0, len(ids))
	for _, i := range ids {
		if item, ok := byID[i]; ok {
			out = append(out, item)
		}
	}
	return out
}
