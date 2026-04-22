package scope

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// Resolution describes a user's effective data scope after grant expansion.
type Resolution struct {
	UserID         int64
	InstitutionIDs map[int64]struct{} // union of descendant sets of all grants
	Permissions    map[string]struct{}
	Roles          []string
}

// Allows reports whether instID is within scope.
func (r *Resolution) Allows(instID int64) bool {
	_, ok := r.InstitutionIDs[instID]
	return ok
}

// HasPermission reports whether the user holds the named permission.
func (r *Resolution) HasPermission(code string) bool {
	_, ok := r.Permissions[code]
	return ok
}

// IDs returns the set as a sorted slice for use in SQL IN (...) predicates.
func (r *Resolution) IDs() []int64 {
	out := make([]int64, 0, len(r.InstitutionIDs))
	for id := range r.InstitutionIDs {
		out = append(out, id)
	}
	return out
}

// Placeholders builds an "IN (?,?,?)" clause sized to the current scope.
// If the scope is empty it returns "IN (NULL)" so the query is guaranteed
// to match nothing. Callers append the args from IDs().
func (r *Resolution) Placeholders() (clause string, args []any) {
	if len(r.InstitutionIDs) == 0 {
		return "IN (NULL)", nil
	}
	ids := r.IDs()
	qs := make([]string, len(ids))
	args = make([]any, len(ids))
	for i, id := range ids {
		qs[i] = "?"
		args[i] = id
	}
	return "IN (" + strings.Join(qs, ",") + ")", args
}

// Resolver loads grants and expands each to its descendant institutions.
type Resolver struct {
	DB *sql.DB
}

func New(db *sql.DB) *Resolver { return &Resolver{DB: db} }

// Resolve composes the full scope + permission set for a user.
func (r *Resolver) Resolve(ctx context.Context, userID int64) (*Resolution, error) {
	perms, roles, err := r.loadPermsAndRoles(ctx, userID)
	if err != nil {
		return nil, err
	}
	grantIDs, err := r.loadGrants(ctx, userID)
	if err != nil {
		return nil, err
	}
	instSet, err := r.expandDescendants(ctx, grantIDs)
	if err != nil {
		return nil, err
	}
	return &Resolution{
		UserID:         userID,
		Permissions:    perms,
		Roles:          roles,
		InstitutionIDs: instSet,
	}, nil
}

func (r *Resolver) loadPermsAndRoles(ctx context.Context, userID int64) (map[string]struct{}, []string, error) {
	rows, err := r.DB.QueryContext(ctx, `
        SELECT r.code, p.code
          FROM user_roles ur
          JOIN roles r ON r.id = ur.role_id
          LEFT JOIN role_permissions rp ON rp.role_id = r.id
          LEFT JOIN permissions p ON p.id = rp.permission_id
         WHERE ur.user_id = ?`, userID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	perms := map[string]struct{}{}
	roleSet := map[string]struct{}{}
	for rows.Next() {
		var role string
		var perm sql.NullString
		if err := rows.Scan(&role, &perm); err != nil {
			return nil, nil, err
		}
		roleSet[role] = struct{}{}
		if perm.Valid {
			perms[perm.String] = struct{}{}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	roles := make([]string, 0, len(roleSet))
	for r := range roleSet {
		roles = append(roles, r)
	}
	return perms, roles, nil
}

func (r *Resolver) loadGrants(ctx context.Context, userID int64) ([]int64, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT institution_id FROM scope_grants WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// expandDescendants walks the institution tree with a recursive CTE rooted at
// each grant, producing the union of all descendant ids (inclusive).
func (r *Resolver) expandDescendants(ctx context.Context, grantIDs []int64) (map[int64]struct{}, error) {
	out := map[int64]struct{}{}
	if len(grantIDs) == 0 {
		return out, nil
	}
	qs := make([]string, len(grantIDs))
	args := make([]any, len(grantIDs))
	for i, id := range grantIDs {
		qs[i] = "?"
		args[i] = id
	}
	q := fmt.Sprintf(`
        WITH RECURSIVE tree AS (
            SELECT id, parent_id FROM institutions WHERE id IN (%s)
            UNION ALL
            SELECT i.id, i.parent_id
              FROM institutions i
              JOIN tree t ON i.parent_id = t.id
        )
        SELECT DISTINCT id FROM tree`, strings.Join(qs, ","))
	rows, err := r.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("scope: expand descendants: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = struct{}{}
	}
	return out, rows.Err()
}
