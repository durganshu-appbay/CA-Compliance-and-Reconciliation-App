// Package onboarding holds the onboarding questions (plan 1.3) and each company's answers.
// The question tree is data (table question_sets); which questions show is decided here, on the
// server, from each question's "showIf" expression over the other answers.
package onboarding

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/vm"
)

// Question types.
const (
	TypeYesNo       = "yes_no"
	TypeSingle      = "single"
	TypeMulti       = "multi"
	TypeMoney       = "money"   // whole paise; entered as rupees text
	TypeInteger     = "integer" // a count, 0 or more
	TypeDate        = "date"    // "YYYY-MM-DD"
	TypeText        = "text"
	TypeStates      = "states"       // GST state codes
	TypeStateCounts = "state_counts" // [{state, count}]
)

var knownTypes = []string{TypeYesNo, TypeSingle, TypeMulti, TypeMoney, TypeInteger, TypeDate, TypeText, TypeStates, TypeStateCounts}

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Question struct {
	Key           string   `json:"key"`
	Type          string   `json:"type"`
	Text          string   `json:"text"`
	Help          string   `json:"help,omitempty"`
	ShowIf        string   `json:"showIf,omitempty"`
	Options       []Option `json:"options,omitempty"`
	AllowNegative bool     `json:"allowNegative,omitempty"`
}

type Section struct {
	Key       string     `json:"key"`
	Title     string     `json:"title"`
	ShowIf    string     `json:"showIf,omitempty"`
	Questions []Question `json:"questions"`
}

// questionSet is a parsed question tree with its conditions compiled.
type questionSet struct {
	version    int
	sections   []Section
	byKey      map[string]Question
	sectionOf  map[string]string      // question key -> section key
	conditions map[string]*vm.Program // by "section:KEY" or question key
	condRefs   map[string][]string    // question keys each condition reads, by the same id
}

// parseSet reads and checks a question tree: keys are unique, types and options are valid, and
// every condition compiles against the known question keys and returns a boolean.
func parseSet(version int, raw []byte) (*questionSet, error) {
	var def struct {
		Sections []Section `json:"sections"`
	}
	if err := json.Unmarshal(raw, &def); err != nil {
		return nil, fmt.Errorf("question set %d: %w", version, err)
	}
	qs := &questionSet{version: version, sections: def.Sections, byKey: map[string]Question{}, sectionOf: map[string]string{},
		conditions: map[string]*vm.Program{}, condRefs: map[string][]string{}}
	for _, s := range def.Sections {
		for _, q := range s.Questions {
			qs.sectionOf[q.Key] = s.Key
			if _, dup := qs.byKey[q.Key]; dup || q.Key == "" {
				return nil, fmt.Errorf("question set %d: question key %q is empty or repeated", version, q.Key)
			}
			if !slices.Contains(knownTypes, q.Type) {
				return nil, fmt.Errorf("question set %d: %s has unknown type %q", version, q.Key, q.Type)
			}
			if (q.Type == TypeSingle || q.Type == TypeMulti) != (len(q.Options) > 0) {
				return nil, fmt.Errorf("question set %d: %s: only single and multi questions have options", version, q.Key)
			}
			qs.byKey[q.Key] = q
		}
	}

	env := qs.emptyEnv()
	compile := func(id, cond string) error {
		if cond == "" {
			return nil
		}
		p, err := expr.Compile(cond, expr.Env(env), expr.AsBool())
		if err != nil {
			return fmt.Errorf("question set %d: condition of %s: %w", version, id, err)
		}
		refs, err := references(cond, env)
		if err != nil {
			return fmt.Errorf("question set %d: condition of %s: %w", version, id, err)
		}
		qs.conditions[id] = p
		qs.condRefs[id] = refs
		return nil
	}
	for _, s := range def.Sections {
		if err := compile("section:"+s.Key, s.ShowIf); err != nil {
			return nil, err
		}
		for _, q := range s.Questions {
			if err := compile(q.Key, q.ShowIf); err != nil {
				return nil, err
			}
		}
	}
	return qs, nil
}

// emptyEnv has every question key, unanswered (nil).
func (qs *questionSet) emptyEnv() map[string]any {
	env := make(map[string]any, len(qs.byKey))
	for k := range qs.byKey {
		env[k] = nil
	}
	return env
}

// shows reports whether the condition with this id is met; no condition means it shows.
func (qs *questionSet) shows(id string, env map[string]any) (bool, error) {
	p := qs.conditions[id]
	if p == nil {
		return true, nil
	}
	out, err := expr.Run(p, env)
	if err != nil {
		return false, fmt.Errorf("condition of %s: %w", id, err)
	}
	return out.(bool), nil
}

// awaiting returns the questions to answer before key's answer is known: key itself if it shows
// and is unanswered; if it is hidden, the unanswered questions its conditions (and its
// section's) depend on, followed back until a shown question is reached. A question hidden by
// conditions whose inputs are all answered awaits nothing: it does not apply.
func (qs *questionSet) awaiting(key string, facts map[string]any, visible map[string]bool, depth int) []string {
	if facts[key] != nil || depth > len(qs.byKey) {
		return nil
	}
	if visible[key] {
		return []string{key}
	}
	var out []string
	for _, id := range []string{"section:" + qs.sectionOf[key], key} {
		for _, ref := range qs.condRefs[id] {
			out = appendNew(out, qs.awaiting(ref, facts, visible, depth+1)...)
		}
	}
	return out
}

// visibleKeys returns the keys of the questions that show for these answers (typed values).
// A question shows when its section and its own condition are both met.
func (qs *questionSet) visibleKeys(answers map[string]any) (map[string]bool, error) {
	env := qs.emptyEnv()
	for k, v := range answers {
		if _, ok := env[k]; ok {
			env[k] = v
		}
	}
	vis := map[string]bool{}
	for _, s := range qs.sections {
		ok, err := qs.shows("section:"+s.Key, env)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		for _, q := range s.Questions {
			ok, err := qs.shows(q.Key, env)
			if err != nil {
				return nil, err
			}
			if ok {
				vis[q.Key] = true
			}
		}
	}
	return vis, nil
}
