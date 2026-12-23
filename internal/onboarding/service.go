package onboarding

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// ValidationError maps a question key to a message.
type ValidationError map[string]string

func (v ValidationError) Error() string {
	ks := make([]string, 0, len(v))
	for k, m := range v {
		ks = append(ks, k+": "+m)
	}
	slices.Sort(ks)
	return "invalid answers: " + strings.Join(ks, "; ")
}

// FieldErrors lets the HTTP layer show each message next to its question.
func (v ValidationError) FieldErrors() map[string]string { return v }

// View is what the onboarding screen shows: the visible questions with their answers.
type View struct {
	Version  int           `json:"version"`
	Sections []SectionView `json:"sections"`
	Answered int           `json:"answered"`
	Total    int           `json:"total"`
}

type SectionView struct {
	Key       string         `json:"key"`
	Title     string         `json:"title"`
	Questions []QuestionView `json:"questions"`
}

// QuestionView is a question and its answer (nil when unanswered). Money answers are paise.
type QuestionView struct {
	Question
	Answer any `json:"answer"`
}

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Get returns the onboarding view of one of the user's firm's companies.
func (s *Service) Get(ctx context.Context, u auth.User, companyID int64) (View, error) {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return View{}, err
	}
	qs, answers, err := load(ctx, q, companyID)
	if err != nil {
		return View{}, err
	}
	return view(qs, answers)
}

// Save sets or clears (JSON null) answers, then returns the new view. All changes are checked
// first; if any is invalid nothing is saved. An answer to a question that does not show, once
// all the changes are applied, is refused.
func (s *Service) Save(ctx context.Context, u auth.User, companyID int64, changes map[string]json.RawMessage) (View, error) {
	var out View
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if err := checkCompany(ctx, q, u, companyID); err != nil {
			return err
		}
		qs, answers, err := load(ctx, q, companyID)
		if err != nil {
			return err
		}
		codes, err := stateCodes(ctx, q)
		if err != nil {
			return err
		}

		verr := ValidationError{}
		stored := map[string]json.RawMessage{}
		next := maps.Clone(answers)
		for key, raw := range changes {
			question, ok := qs.byKey[key]
			if !ok {
				verr[key] = "is not a question"
				continue
			}
			if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
				delete(next, key)
				stored[key] = nil
				continue
			}
			st, typed, err := parseValue(question, raw, codes)
			if err != nil {
				verr[key] = err.Error()
				continue
			}
			next[key] = typed
			stored[key] = st
		}
		if len(verr) == 0 {
			visible, err := qs.visibleKeys(next)
			if err != nil {
				return err
			}
			for key, st := range stored {
				if st != nil && !visible[key] {
					verr[key] = "does not apply, given the other answers"
				}
			}
		}
		if len(verr) > 0 {
			return verr
		}

		for key, st := range stored {
			old := answers[key]
			if st == nil {
				if old == nil {
					continue
				}
				if err := q.DeleteCompanyAnswer(ctx, dbgen.DeleteCompanyAnswerParams{CompanyID: companyID, QuestionKey: key}); err != nil {
					return err
				}
			} else if err := q.UpsertCompanyAnswer(ctx, dbgen.UpsertCompanyAnswerParams{FirmID: u.FirmID, CompanyID: companyID,
				QuestionKey: key, Value: st, AnsweredBy: u.ID}); err != nil {
				return err
			}
			if err := audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "company_answer",
				EntityID: strconv.FormatInt(companyID, 10) + ":" + key, Action: "answer", Old: old, New: next[key]}); err != nil {
				return err
			}
		}
		out, err = view(qs, next)
		return err
	})
	if err != nil {
		return View{}, err
	}
	return out, nil
}

// Preview returns the view as it would be with unsaved changes applied, so follow-up
// questions can show before Save. Nothing is stored or audited. Which questions show follows
// the changes; the answers and the answered count stay the saved ones. A change that Save would
// refuse (an unknown question or an invalid value) is left out.
func (s *Service) Preview(ctx context.Context, u auth.User, companyID int64, changes map[string]json.RawMessage) (View, error) {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return View{}, err
	}
	qs, answers, err := load(ctx, q, companyID)
	if err != nil {
		return View{}, err
	}
	codes, err := stateCodes(ctx, q)
	if err != nil {
		return View{}, err
	}
	next := maps.Clone(answers)
	for key, raw := range changes {
		question, ok := qs.byKey[key]
		if !ok {
			continue
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			delete(next, key)
			continue
		}
		if _, typed, err := parseValue(question, raw, codes); err == nil {
			next[key] = typed
		}
	}
	return viewWith(qs, next, answers)
}

// stateCodes lists the GST state codes an answer may use.
func stateCodes(ctx context.Context, q *dbgen.Queries) ([]string, error) {
	states, err := q.StateCodesByName(ctx)
	if err != nil {
		return nil, err
	}
	codes := make([]string, len(states))
	for i, st := range states {
		codes[i] = st.Code
	}
	return codes, nil
}

func checkCompany(ctx context.Context, q *dbgen.Queries, u auth.User, companyID int64) error {
	ok, err := q.CompanyInFirm(ctx, dbgen.CompanyInFirmParams{ID: companyID, FirmID: u.FirmID})
	if err != nil {
		return err
	}
	if !ok {
		return companies.ErrNotFound
	}
	return nil
}

// load reads the latest question set and the company's stored answers, typed.
func load(ctx context.Context, q *dbgen.Queries, companyID int64) (*questionSet, map[string]any, error) {
	row, err := q.LatestQuestionSet(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("load question set: %w", err)
	}
	qs, err := parseSet(int(row.Version), row.Definition)
	if err != nil {
		return nil, nil, err
	}
	rows, err := q.ListCompanyAnswers(ctx, companyID)
	if err != nil {
		return nil, nil, err
	}
	answers := map[string]any{}
	for _, r := range rows {
		question, ok := qs.byKey[r.QuestionKey]
		if !ok {
			continue // a question dropped from a later set; its answer stays stored, unused
		}
		v, err := typedFromStored(question, r.Value)
		if err != nil {
			return nil, nil, fmt.Errorf("stored answer %s: %w", r.QuestionKey, err)
		}
		answers[r.QuestionKey] = v
	}
	return qs, answers, nil
}

func view(qs *questionSet, answers map[string]any) (View, error) {
	return viewWith(qs, answers, answers)
}

// viewWith shows the questions that the answers in shownBy make visible, with the answers in answers.
func viewWith(qs *questionSet, shownBy, answers map[string]any) (View, error) {
	visible, err := qs.visibleKeys(shownBy)
	if err != nil {
		return View{}, err
	}
	v := View{Version: qs.version, Sections: []SectionView{}}
	for _, s := range qs.sections {
		sv := SectionView{Key: s.Key, Title: s.Title}
		for _, q := range s.Questions {
			if !visible[q.Key] {
				continue
			}
			a := answers[q.Key]
			sv.Questions = append(sv.Questions, QuestionView{Question: q, Answer: a})
			v.Total++
			if a != nil {
				v.Answered++
			}
		}
		if len(sv.Questions) > 0 {
			v.Sections = append(v.Sections, sv)
		}
	}
	return v, nil
}
