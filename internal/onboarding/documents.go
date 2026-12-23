package onboarding

import (
	"context"
	"fmt"

	"github.com/expr-lang/expr"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// DocumentResult is a document to collect, or one that cannot be decided yet.
type DocumentResult struct {
	Code         string   `json:"code"`
	Name         string   `json:"name"`
	Group        string   `json:"group"` // once, monthly, yearly or extra
	Status       string   `json:"status"`
	WaitingFor   []string `json:"waitingFor"`
	NotInTally   bool     `json:"notInTally"` // needed only because the books are not in Tally
	NeedsCACheck bool     `json:"needsCaCheck"`
}

// DocumentsView is the company's document list (plan 1.6).
type DocumentsView struct {
	Documents []DocumentResult `json:"documents"`
	NotNeeded int              `json:"notNeeded"`
}

// Documents decides which documents to collect from the company, from its answers and details,
// the same way Forms decides forms. A document needed "only if not in Tally" is left out when the
// books are in Tally, and cannot be decided until the accounting software is entered.
func (s *Service) Documents(ctx context.Context, u auth.User, companyID int64) (DocumentsView, error) {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return DocumentsView{}, err
	}
	qs, facts, visible, err := companyFacts(ctx, q, companyID)
	if err != nil {
		return DocumentsView{}, err
	}
	reqs, err := q.ListDocumentRequirements(ctx)
	if err != nil {
		return DocumentsView{}, err
	}
	env := typedEnv(qs, nil)
	view := DocumentsView{Documents: []DocumentResult{}}
	for _, d := range reqs {
		p, err := expr.Compile(d.Condition, expr.Env(env), expr.AsBool())
		if err != nil {
			return DocumentsView{}, fmt.Errorf("document %s: %w", d.Code, err)
		}
		refs, err := references(d.Condition, env)
		if err != nil {
			return DocumentsView{}, fmt.Errorf("document %s: %w", d.Code, err)
		}
		status, waiting, err := decide(rule{id: d.Code, program: p, refs: refs}, qs, facts, visible, nil)
		if err != nil {
			return DocumentsView{}, err
		}
		if status != "" && d.NotInTally {
			switch facts[factSoftware] {
			case nil:
				status, waiting = CannotDecide, appendNew(waiting, derivedWaiting[factSoftware])
			case "tally":
				status = ""
			}
		}
		if status == "" {
			view.NotNeeded++
			continue
		}
		if waiting == nil {
			waiting = []string{}
		}
		view.Documents = append(view.Documents, DocumentResult{Code: d.Code, Name: d.Name, Group: d.Grouping,
			Status: status, WaitingFor: waiting, NotInTally: d.NotInTally, NeedsCACheck: !d.CaChecked})
	}
	return view, nil
}
