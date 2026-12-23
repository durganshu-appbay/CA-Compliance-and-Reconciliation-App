package onboarding

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/parser"
	"github.com/expr-lang/expr/vm"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// Form outcomes.
const (
	Applies      = "applies"
	CannotDecide = "cannot_decide"
)

// FormResult is one form that applies, or that cannot be decided yet.
type FormResult struct {
	Code       string   `json:"code"`
	Name       string   `json:"name"`
	Number     string   `json:"number"`    // e.g. "Form 140"
	OldNumber  string   `json:"oldNumber"` // e.g. "26Q"; "" if none
	Authority  string   `json:"authority"`
	Status     string   `json:"status"`
	Because    []string `json:"because"`    // the rules (plan 1.4 rows) behind the result
	WaitingFor []string `json:"waitingFor"` // what is needed to decide; empty when it applies
	// NeedsCACheck is true until a CA has confirmed every rule and threshold behind the result.
	NeedsCACheck bool `json:"needsCaCheck"`
}

// FormsView is the company's form list as of a date.
type FormsView struct {
	AsOf          string       `json:"asOf"`
	Forms         []FormResult `json:"forms"`
	NotApplicable int          `json:"notApplicable"`
}

// Facts derived from the company details rather than asked.
const (
	// factQRMP: true if any GSTIN files quarterly (QRMP), false if none does, unknown (nil) if a
	// GSTIN's frequency has not been entered.
	factQRMP = "any_gstin_qrmp"
	// factSoftware: the accounting software (tally, other or none); unknown until it is entered.
	factSoftware = "accounting_software"
	// factGSTINCount: the number of GSTINs entered.
	factGSTINCount = "gstin_count"
	// factMidYear: the company was onboarded in a month other than April.
	factMidYear = "mid_year"
)

// derivedTypes gives each derived fact a value of its type, for type-checking conditions.
var derivedTypes = map[string]any{factQRMP: false, factSoftware: "", factGSTINCount: int64(0), factMidYear: false}

// derivedWaiting says what to fill in when a derived fact is unknown.
var derivedWaiting = map[string]string{
	factQRMP:     "Company details: the filing frequency of each GSTIN",
	factSoftware: "Company details: the accounting software",
}

// companyFacts returns the company's question set, its answers to the questions that show,
// plus the derived facts, and which questions show.
func companyFacts(ctx context.Context, q *dbgen.Queries, companyID int64) (*questionSet, map[string]any, map[string]bool, error) {
	qs, answers, err := load(ctx, q, companyID)
	if err != nil {
		return nil, nil, nil, err
	}
	visible, err := qs.visibleKeys(answers)
	if err != nil {
		return nil, nil, nil, err
	}
	facts := map[string]any{}
	for k, v := range answers {
		if visible[k] {
			facts[k] = v
		}
	}
	gstins, err := q.ListCompanyGSTINs(ctx, companyID)
	if err != nil {
		return nil, nil, nil, err
	}
	facts[factQRMP] = anyQRMP(gstins)
	facts[factGSTINCount] = int64(len(gstins))
	software, err := q.CompanySoftware(ctx, companyID)
	if err != nil {
		return nil, nil, nil, err
	}
	if software != "" {
		facts[factSoftware] = software
	}
	onboarded, err := q.CompanyOnboardedOn(ctx, companyID)
	if err != nil {
		return nil, nil, nil, err
	}
	facts[factMidYear] = onboarded.Time.Month() != time.April
	return qs, facts, visible, nil
}

const thresholdPrefix = "t_"

type threshold struct {
	description string
	value       *int64 // nil: not yet entered
	caChecked   bool
}

type rule struct {
	id, description string
	forms           []string
	caChecked       bool
	program         *vm.Program
	refs            []string // question keys, factQRMP and t_ names the condition reads
}

// Forms decides which forms apply to the company on asOf, from its answers that currently
// show, its GSTINs, and the rules and thresholds in force on that date. A rule applies when its
// condition is true. When it is false or cannot be evaluated while a question it reads is still
// unanswered, or a threshold it reads has no value, the result is "cannot decide"; otherwise
// the rule does not apply. Answers to questions that do not show count as "not relevant".
func (s *Service) Forms(ctx context.Context, u auth.User, companyID int64, asOf time.Time) (FormsView, error) {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return FormsView{}, err
	}
	qs, facts, visible, err := companyFacts(ctx, q, companyID)
	if err != nil {
		return FormsView{}, err
	}
	thresholds, err := loadThresholds(ctx, q, asOf)
	if err != nil {
		return FormsView{}, err
	}
	rules, err := loadRules(ctx, q, qs, thresholds, asOf)
	if err != nil {
		return FormsView{}, err
	}
	forms, err := q.ListForms(ctx)
	if err != nil {
		return FormsView{}, err
	}

	results := map[string]*FormResult{}
	for _, r := range rules {
		status, waiting, err := decide(r, qs, facts, visible, thresholds)
		if err != nil {
			return FormsView{}, err
		}
		if status == "" {
			continue
		}
		caChecked := r.caChecked
		for _, ref := range r.refs {
			if t, ok := thresholds[ref]; ok && !t.caChecked {
				caChecked = false
			}
		}
		for _, code := range r.forms {
			fr := results[code]
			if fr == nil {
				fr = &FormResult{Code: code, Status: status, Because: []string{}, WaitingFor: []string{}}
				results[code] = fr
			}
			switch {
			case status == Applies && fr.Status != Applies:
				*fr = FormResult{Code: code, Status: Applies, Because: []string{}, WaitingFor: []string{}}
				fallthrough
			case status == fr.Status:
				fr.Because = appendNew(fr.Because, r.description)
				fr.WaitingFor = appendNew(fr.WaitingFor, waiting...)
				fr.NeedsCACheck = fr.NeedsCACheck || !caChecked
			}
		}
	}

	view := FormsView{AsOf: asOf.Format(time.DateOnly), Forms: []FormResult{}}
	for _, f := range forms {
		fr := results[f.Code]
		if fr == nil {
			view.NotApplicable++
			continue
		}
		fr.Name, fr.Number, fr.OldNumber, fr.Authority = f.Name, f.NumberNew, f.NumberOld, f.Authority
		view.Forms = append(view.Forms, *fr)
	}
	return view, nil
}

// decide evaluates one rule: Applies, CannotDecide (with what is awaited), or "" (does not apply).
func decide(r rule, qs *questionSet, facts map[string]any, visible map[string]bool, thresholds map[string]threshold) (string, []string, error) {
	env := map[string]any{}
	var waiting []string
	for _, ref := range r.refs {
		switch {
		case strings.HasPrefix(ref, thresholdPrefix):
			t := thresholds[ref]
			if t.value == nil {
				env[ref] = nil
				waiting = append(waiting, "Value not yet entered: "+t.description)
			} else {
				env[ref] = *t.value
			}
		case derivedTypes[ref] != nil:
			env[ref] = facts[ref]
			if facts[ref] == nil {
				waiting = append(waiting, derivedWaiting[ref])
			}
		default:
			env[ref] = facts[ref]
			for _, k := range qs.awaiting(ref, facts, visible, 0) {
				waiting = appendNew(waiting, "Answer: "+qs.byKey[k].Text)
			}
		}
	}
	out, err := expr.Run(r.program, env)
	if err == nil && out == true {
		return Applies, nil, nil
	}
	if len(waiting) > 0 {
		return CannotDecide, waiting, nil
	}
	return "", nil, nil
}

func loadThresholds(ctx context.Context, q *dbgen.Queries, asOf time.Time) (map[string]threshold, error) {
	rows, err := q.ListThresholds(ctx)
	if err != nil {
		return nil, err
	}
	// Every key is known (so rules compile); the value is the one in force on asOf, if any.
	out := map[string]threshold{}
	var from = map[string]time.Time{}
	for _, r := range rows {
		name := thresholdPrefix + r.Key
		if _, ok := out[name]; !ok {
			out[name] = threshold{description: r.Description}
		}
		if !inForce(r.EffectiveFrom, r.EffectiveTo, asOf) {
			continue
		}
		start := r.EffectiveFrom.Time // zero when there is no known start
		if prev, ok := from[name]; ok && !start.After(prev) {
			continue
		}
		from[name] = start
		t := threshold{description: r.Description, caChecked: r.CaChecked}
		if r.Value.Valid {
			v := r.Value.Int64
			t.value = &v
		}
		out[name] = t
	}
	return out, nil
}

func loadRules(ctx context.Context, q *dbgen.Queries, qs *questionSet, thresholds map[string]threshold, asOf time.Time) ([]rule, error) {
	rows, err := q.ListApplicabilityRules(ctx)
	if err != nil {
		return nil, err
	}
	env := typedEnv(qs, thresholds)
	var out []rule
	for _, r := range rows {
		if !inForce(r.EffectiveFrom, r.EffectiveTo, asOf) {
			continue
		}
		p, err := expr.Compile(r.Condition, expr.Env(env), expr.AsBool())
		if err != nil {
			return nil, fmt.Errorf("rule %s: %w", r.ID, err)
		}
		refs, err := references(r.Condition, env)
		if err != nil {
			return nil, fmt.Errorf("rule %s: %w", r.ID, err)
		}
		out = append(out, rule{id: r.ID, description: r.Description, forms: r.Forms, caChecked: r.CaChecked, program: p, refs: refs})
	}
	return out, nil
}

// typedEnv gives every name a rule may read a value of its type, so conditions type-check
// (e.g. a money answer compared with a threshold). At run time unanswered names are nil.
func typedEnv(qs *questionSet, thresholds map[string]threshold) map[string]any {
	env := maps.Clone(derivedTypes)
	for k, q := range qs.byKey {
		switch q.Type {
		case TypeYesNo:
			env[k] = false
		case TypeMoney, TypeInteger:
			env[k] = int64(0)
		case TypeMulti, TypeStates:
			env[k] = []string{}
		case TypeStateCounts:
			env[k] = []StateCount{}
		default:
			env[k] = ""
		}
	}
	for name := range thresholds {
		env[name] = int64(0)
	}
	return env
}

// references lists the names in env that the condition reads.
func references(condition string, env map[string]any) ([]string, error) {
	tree, err := parser.Parse(condition)
	if err != nil {
		return nil, err
	}
	v := &identVisitor{env: env}
	ast.Walk(&tree.Node, v)
	slices.Sort(v.names)
	return slices.Compact(v.names), nil
}

type identVisitor struct {
	env   map[string]any
	names []string
}

func (v *identVisitor) Visit(node *ast.Node) {
	if id, ok := (*node).(*ast.IdentifierNode); ok {
		if _, known := v.env[id.Value]; known {
			v.names = append(v.names, id.Value)
		}
	}
}

func anyQRMP(gstins []dbgen.ListCompanyGSTINsRow) any {
	unknown := false
	for _, g := range gstins {
		switch g.FilingFrequency {
		case "qrmp":
			return true
		case "":
			unknown = true
		}
	}
	if unknown {
		return nil
	}
	return false
}

func inForce(from, to pgtype.Date, asOf time.Time) bool {
	return (!from.Valid || !from.Time.After(asOf)) && (!to.Valid || !to.Time.Before(asOf))
}

func appendNew(list []string, items ...string) []string {
	for _, it := range items {
		if !slices.Contains(list, it) {
			list = append(list, it)
		}
	}
	return list
}
