package tally

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/llm"
)

// ErrNoLLM is returned when suggestions are asked for but no language model is set up.
var ErrNoLLM = errors.New("tally: no language model is set up for suggestions (CA_LLM_URL)")

// SuggestCategoriesArgs is River's job that asks the language model for categories of a
// company's ledgers that no rule categorises (plan 2.7). The model's answer is only a hint.
type SuggestCategoriesArgs struct {
	FirmID    int64 `json:"firmId"`
	CompanyID int64 `json:"companyId"`
}

func (SuggestCategoriesArgs) Kind() string { return "llm_suggest_categories" }

// SuggestCategoriesWorker runs the job.
type SuggestCategoriesWorker struct {
	river.WorkerDefaults[SuggestCategoriesArgs]
	svc *Service
	llm *llm.Client
}

func (w *SuggestCategoriesWorker) Work(ctx context.Context, job *river.Job[SuggestCategoriesArgs]) error {
	_, err := w.svc.SuggestCategories(ctx, w.llm, job.Args.FirmID, job.Args.CompanyID)
	return err
}

// UseJobs gives the service the River client that runs the language model's jobs.
func (s *Service) UseJobs(jobs *river.Client[pgx.Tx]) { s.jobs = jobs }

// SuggestionsOn says whether a language model is set up to suggest categories.
func (s *Service) SuggestionsOn() bool { return s.jobs != nil }

// RequestSuggestions queues the job that suggests categories for the company's ledgers.
func (s *Service) RequestSuggestions(ctx context.Context, u auth.User, companyID int64) error {
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return err
	}
	if s.jobs == nil {
		return ErrNoLLM
	}
	_, err := s.jobs.Insert(ctx, SuggestCategoriesArgs{FirmID: u.FirmID, CompanyID: companyID}, &river.InsertOpts{MaxAttempts: 3})
	return err
}

// SuggestCategories asks the model for a category of each ledger with none, and keeps an answer
// only when it is one of the categories. Ledger names are masked by the llm client, with the
// company's and its parties' names removed. It returns how many suggestions it kept.
func (s *Service) SuggestCategories(ctx context.Context, c *llm.Client, firmID, companyID int64) (int, error) {
	q := dbgen.New(s.pool)
	rows, err := q.LedgerCategoryList(ctx, companyID)
	if err != nil {
		return 0, err
	}
	opts, err := q.LedgerCategoryOptions(ctx)
	if err != nil {
		return 0, err
	}
	names, err := q.PartyNames(ctx, companyID)
	if err != nil {
		return 0, err
	}
	valid := map[string]bool{}
	var list strings.Builder
	for _, o := range opts {
		valid[o.Code] = true
		fmt.Fprintf(&list, "%s: %s\n", o.Code, o.Label)
	}
	instruction := "You sort the ledgers of an Indian company's books kept in TallyPrime into categories. " +
		"Answer with exactly one category code from this list and nothing else, or unknown if none fits.\n" + list.String()
	kept := 0
	for _, r := range rows {
		if r.Chosen != "" || r.ByRule != "" {
			continue
		}
		answer, err := c.Ask(ctx, llm.Prompt{Instruction: instruction, Names: names,
			Text: fmt.Sprintf("Ledger: %s\nIts group in Tally: %s\nTally's reserved group above it: %s", r.Name, r.Parent, r.PrimaryGroup)})
		if err != nil {
			return kept, err
		}
		code := strings.Trim(strings.ToLower(strings.Fields(answer + " ")[0]), ".,:;\"'`")
		if !valid[code] {
			continue // not a category: nothing is suggested
		}
		if err := q.SaveCategorySuggestion(ctx, dbgen.SaveCategorySuggestionParams{FirmID: firmID, CompanyID: companyID,
			LedgerGuid: r.Guid, Category: code, Model: c.Model()}); err != nil {
			return kept, err
		}
		kept++
	}
	return kept, nil
}
