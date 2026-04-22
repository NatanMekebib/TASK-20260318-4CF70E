package match

import (
	"math"
	"sort"
	"strings"
)

// Weights controls the contribution of each factor to the 0..100 score.
// Defaults sum to 100. Per-position overrides are normalized to 100.
type Weights struct {
	Skills     float64 `json:"skills"`
	Experience float64 `json:"experience"`
	Education  float64 `json:"education"`
	Recency    float64 `json:"recency"`
}

func DefaultWeights() Weights {
	return Weights{Skills: 55, Experience: 20, Education: 15, Recency: 10}
}

func (w Weights) normalize() Weights {
	total := w.Skills + w.Experience + w.Education + w.Recency
	if total <= 0 {
		return DefaultWeights()
	}
	k := 100.0 / total
	return Weights{
		Skills:     w.Skills * k,
		Experience: w.Experience * k,
		Education:  w.Education * k,
		Recency:    w.Recency * k,
	}
}

// Input describes the candidate and position in canonical form.
type Input struct {
	RequiredSkills       []string
	NiceToHave           []string
	MinExperienceYears   int
	MinEducationLevel    int

	CandidateSkills      []string
	CandidateExperience  int
	CandidateEducation   int
	CandidateUpdatedDays int // days since last update; lower is fresher
}

// Features records the raw inputs used to compute the score. Storing them
// alongside the score keeps the explanation reproducible.
type Features struct {
	MatchedSkills     []string `json:"matched_skills"`
	MissingSkills     []string `json:"missing_skills"`
	BonusSkills       []string `json:"bonus_skills"`
	SkillCoverage     float64  `json:"skill_coverage"`
	ExperienceOK      bool     `json:"experience_ok"`
	ExperienceGapYrs  int      `json:"experience_gap_years"`
	EducationOK       bool     `json:"education_ok"`
	EducationGap      int      `json:"education_gap"`
	RecencyDays       int      `json:"recency_days"`
}

// Result is the output of Score.
type Result struct {
	Score    int
	Features Features
	Reasons  []string
	Weights  Weights
}

// Score returns a 0..100 integer plus an explanation. Deterministic.
func Score(in Input, w Weights) Result {
	w = w.normalize()
	req := normalizeTokens(in.RequiredSkills)
	nice := normalizeTokens(in.NiceToHave)
	cand := tokenSet(normalizeTokens(in.CandidateSkills))

	matched, missing := []string{}, []string{}
	for _, s := range req {
		if _, ok := cand[s]; ok {
			matched = append(matched, s)
		} else {
			missing = append(missing, s)
		}
	}
	bonus := []string{}
	for _, s := range nice {
		if _, ok := cand[s]; ok {
			bonus = append(bonus, s)
		}
	}
	sort.Strings(matched)
	sort.Strings(missing)
	sort.Strings(bonus)

	coverage := 0.0
	if len(req) > 0 {
		coverage = float64(len(matched)) / float64(len(req))
	} else {
		coverage = 1.0
	}
	// Nice-to-have contributes up to 20% beyond required coverage, capped.
	if len(nice) > 0 {
		coverage = math.Min(1.0, coverage+0.2*float64(len(bonus))/float64(len(nice)))
	}

	expOK := in.CandidateExperience >= in.MinExperienceYears
	expGap := in.MinExperienceYears - in.CandidateExperience
	expScore := 0.0
	switch {
	case in.MinExperienceYears == 0:
		expScore = 1.0
	case expOK:
		extra := math.Min(1.0, float64(in.CandidateExperience-in.MinExperienceYears)/float64(maxInt(in.MinExperienceYears, 1)))
		expScore = 1.0 + 0.1*extra // cap at 1.1, weighted later
		if expScore > 1.1 {
			expScore = 1.1
		}
	default:
		expScore = math.Max(0, 1.0-float64(expGap)/float64(maxInt(in.MinExperienceYears, 1)))
	}

	eduOK := in.CandidateEducation >= in.MinEducationLevel
	eduGap := in.MinEducationLevel - in.CandidateEducation
	eduScore := 0.0
	switch {
	case in.MinEducationLevel == 0:
		eduScore = 1.0
	case eduOK:
		eduScore = 1.0
	default:
		eduScore = math.Max(0, 1.0-0.5*float64(eduGap))
	}

	// Recency: linearly decays from 1.0 at 0 days to 0.0 at 365 days.
	recency := math.Max(0, 1.0-float64(in.CandidateUpdatedDays)/365.0)

	raw := w.Skills*coverage + w.Experience*math.Min(expScore, 1.1)*1.0 + w.Education*eduScore + w.Recency*recency
	if raw > 100 {
		raw = 100
	}
	if raw < 0 {
		raw = 0
	}
	score := int(math.Round(raw))

	reasons := buildReasons(matched, missing, bonus, expOK, expGap, eduOK, eduGap, in.CandidateUpdatedDays)

	return Result{
		Score: score,
		Features: Features{
			MatchedSkills:    matched,
			MissingSkills:    missing,
			BonusSkills:      bonus,
			SkillCoverage:    coverage,
			ExperienceOK:     expOK,
			ExperienceGapYrs: maxInt(0, expGap),
			EducationOK:      eduOK,
			EducationGap:     maxInt(0, eduGap),
			RecencyDays:      in.CandidateUpdatedDays,
		},
		Reasons: reasons,
		Weights: w,
	}
}

// Jaccard returns |A∩B| / |A∪B| for token sets.
func Jaccard(a, b []string) float64 {
	A := tokenSet(normalizeTokens(a))
	B := tokenSet(normalizeTokens(b))
	if len(A) == 0 && len(B) == 0 {
		return 0
	}
	inter := 0
	for k := range A {
		if _, ok := B[k]; ok {
			inter++
		}
	}
	union := len(A) + len(B) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func normalizeTokens(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]struct{}{}
	for _, s := range in {
		t := strings.ToLower(strings.TrimSpace(s))
		if t == "" {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

func tokenSet(tokens []string) map[string]struct{} {
	m := make(map[string]struct{}, len(tokens))
	for _, t := range tokens {
		m[t] = struct{}{}
	}
	return m
}

func buildReasons(matched, missing, bonus []string, expOK bool, expGap int, eduOK bool, eduGap, recency int) []string {
	r := []string{}
	if len(matched) > 0 {
		r = append(r, plural("%d required skill matched", "%d required skills matched", len(matched)))
	}
	if len(missing) > 0 {
		r = append(r, plural("%d required skill missing", "%d required skills missing", len(missing)))
	}
	if len(bonus) > 0 {
		r = append(r, plural("%d nice-to-have skill matched", "%d nice-to-have skills matched", len(bonus)))
	}
	if expOK {
		r = append(r, "experience requirement met")
	} else if expGap > 0 {
		r = append(r, plural("%d year short of experience requirement", "%d years short of experience requirement", expGap))
	}
	if eduOK {
		r = append(r, "education requirement met")
	} else if eduGap > 0 {
		r = append(r, "education level below requirement")
	}
	if recency <= 30 {
		r = append(r, "profile updated within the last 30 days")
	} else if recency > 180 {
		r = append(r, "profile not updated in over 6 months")
	}
	return r
}

func plural(one, many string, n int) string {
	if n == 1 {
		return strings.Replace(one, "%d", "1", 1)
	}
	return strings.Replace(many, "%d", itoa(n), 1)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
