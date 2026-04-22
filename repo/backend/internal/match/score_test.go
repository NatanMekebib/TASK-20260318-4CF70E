package match

import "testing"

func TestScoreDeterministic(t *testing.T) {
	in := Input{
		RequiredSkills:       []string{"go", "mysql", "gin"},
		NiceToHave:           []string{"kubernetes"},
		MinExperienceYears:   3,
		MinEducationLevel:    2,
		CandidateSkills:      []string{"Go", "mysql", "gin", "docker"},
		CandidateExperience:  5,
		CandidateEducation:   3,
		CandidateUpdatedDays: 15,
	}
	r1 := Score(in, Weights{})
	r2 := Score(in, Weights{})
	if r1.Score != r2.Score {
		t.Fatalf("scoring is not deterministic: %d vs %d", r1.Score, r2.Score)
	}
	if r1.Score < 80 {
		t.Fatalf("expected a strong match, got %d", r1.Score)
	}
	if !r1.Features.ExperienceOK || !r1.Features.EducationOK {
		t.Fatal("expected experience+education to be satisfied")
	}
	if len(r1.Features.MatchedSkills) != 3 {
		t.Fatalf("expected 3 matched skills, got %v", r1.Features.MatchedSkills)
	}
}

func TestScorePenalizesMissingSkills(t *testing.T) {
	strong := Score(Input{
		RequiredSkills:      []string{"go", "mysql"},
		CandidateSkills:     []string{"go", "mysql"},
		MinExperienceYears:  2,
		CandidateExperience: 2,
	}, Weights{})
	weak := Score(Input{
		RequiredSkills:      []string{"go", "mysql"},
		CandidateSkills:     []string{"python"},
		MinExperienceYears:  2,
		CandidateExperience: 2,
	}, Weights{})
	if strong.Score <= weak.Score {
		t.Fatalf("expected stronger score to beat weak: %d vs %d", strong.Score, weak.Score)
	}
}

func TestJaccard(t *testing.T) {
	if got := Jaccard([]string{"a", "b"}, []string{"b", "c"}); got < 0.33 || got > 0.34 {
		t.Fatalf("unexpected jaccard: %v", got)
	}
	if got := Jaccard([]string{"a"}, []string{"a"}); got != 1.0 {
		t.Fatalf("expected 1.0 for identical sets, got %v", got)
	}
	if got := Jaccard([]string{}, []string{}); got != 0 {
		t.Fatalf("expected 0 for both-empty, got %v", got)
	}
}
