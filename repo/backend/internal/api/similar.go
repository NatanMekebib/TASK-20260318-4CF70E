package api

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/pharmaops/backend/internal/match"
	"github.com/pharmaops/backend/internal/scope"
)

type similarCandidate struct {
	ID         int64    `json:"id"`
	Name       string   `json:"name"`
	Similarity float64  `json:"similarity"`
	Skills     []string `json:"skills"`
}

// findSimilarCandidates returns top-N candidates with Jaccard >= threshold,
// excluding the anchor. Scans all in-scope non-canonical candidates; scale
// is bounded by the intranet workload and we can add a bitmap index later.
func findSimilarCandidates(ctx context.Context, h *HandlerCtx, anchorSkills []string, excludeID int64, res *scope.Resolution) ([]similarCandidate, error) {
	clause, args := res.Placeholders()
	q := `SELECT id, name, skills
            FROM candidates
           WHERE institution_id ` + clause + ` AND canonical_id IS NULL AND id <> ?`
	args = append(args, excludeID)
	rows, err := h.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type scored struct {
		sim similarCandidate
	}
	var all []scored
	for rows.Next() {
		var id int64
		var name string
		var raw []byte
		if err := rows.Scan(&id, &name, &raw); err != nil {
			return nil, err
		}
		var skills []string
		_ = json.Unmarshal(raw, &skills)
		sim := match.Jaccard(anchorSkills, skills)
		if sim < h.Cfg.Match.SimilarThreshold {
			continue
		}
		all = append(all, scored{sim: similarCandidate{
			ID: id, Name: name, Similarity: round2(sim), Skills: skills,
		}})
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].sim.Similarity != all[j].sim.Similarity {
			return all[i].sim.Similarity > all[j].sim.Similarity
		}
		return all[i].sim.ID < all[j].sim.ID
	})
	if len(all) > h.Cfg.Match.SimilarTopN {
		all = all[:h.Cfg.Match.SimilarTopN]
	}
	out := make([]similarCandidate, len(all))
	for i, s := range all {
		out[i] = s.sim
	}
	return out, nil
}

type similarPosition struct {
	ID         int64    `json:"id"`
	Code       string   `json:"code"`
	Title      string   `json:"title"`
	Similarity float64  `json:"similarity"`
	Skills     []string `json:"required_skills"`
}

func findSimilarPositions(ctx context.Context, h *HandlerCtx, anchorSkills []string, excludeID int64, res *scope.Resolution) ([]similarPosition, error) {
	clause, args := res.Placeholders()
	q := `SELECT id, code, title, required_skills
            FROM positions
           WHERE institution_id ` + clause + ` AND status = 'open' AND id <> ?`
	args = append(args, excludeID)
	rows, err := h.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type scored struct {
		sim similarPosition
	}
	var all []scored
	for rows.Next() {
		var id int64
		var code, title string
		var raw []byte
		if err := rows.Scan(&id, &code, &title, &raw); err != nil {
			return nil, err
		}
		var skills []string
		_ = json.Unmarshal(raw, &skills)
		sim := match.Jaccard(anchorSkills, skills)
		if sim < h.Cfg.Match.SimilarThreshold {
			continue
		}
		all = append(all, scored{sim: similarPosition{
			ID: id, Code: code, Title: title, Similarity: round2(sim), Skills: skills,
		}})
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].sim.Similarity != all[j].sim.Similarity {
			return all[i].sim.Similarity > all[j].sim.Similarity
		}
		return all[i].sim.ID < all[j].sim.ID
	})
	if len(all) > h.Cfg.Match.SimilarTopN {
		all = all[:h.Cfg.Match.SimilarTopN]
	}
	out := make([]similarPosition, len(all))
	for i, s := range all {
		out[i] = s.sim
	}
	return out, nil
}

func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100
}
