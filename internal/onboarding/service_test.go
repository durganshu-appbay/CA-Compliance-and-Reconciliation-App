package onboarding_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/onboarding"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
)

type fixture struct {
	pool   *pgxpool.Pool
	s      *onboarding.Service
	u      auth.User
	other  auth.User
	compID int64
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	return newFixtureOn(t, dbtest.New(t))
}

// newFixtureOn sets up the test firm, users and company on the given database pool.
func newFixtureOn(t *testing.T, pool *pgxpool.Pool) fixture {
	t.Helper()
	ctx := context.Background()
	a := auth.NewService(pool, time.Hour)
	u, err := a.CreateUser(ctx, "Test Firm", "trainee@example.test", "Test Trainee", auth.RoleTrainee, "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	other, err := a.CreateUser(ctx, "Other Firm", "other@example.test", "Other", auth.RoleCA, "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	c, err := companies.NewService(pool).CreateInFirm(ctx, u, "Shree Test Traders Pvt Ltd", "AAACS1234Q", nil)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{pool: pool, s: onboarding.NewService(pool), u: u, other: other, compID: c.ID}
}

func keys(v onboarding.View) map[string]any {
	out := map[string]any{}
	for _, s := range v.Sections {
		for _, q := range s.Questions {
			out[q.Key] = q.Answer
		}
	}
	return out
}

func answers(m map[string]string) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for k, v := range m {
		out[k] = json.RawMessage(v)
	}
	return out
}

// The question set stored by the migration must parse: unique keys, known types, options only
// where needed, and every condition compiling against known keys. Get fails otherwise.
func TestStoredQuestionSetIsValid(t *testing.T) {
	f := newFixture(t)
	v, err := f.s.Get(context.Background(), f.u, f.compID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Version != 2 || len(v.Sections) == 0 {
		t.Errorf("version %d, %d sections", v.Version, len(v.Sections))
	}
}

func TestWhichQuestionsShow(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	v, err := f.s.Get(ctx, f.u, f.compID)
	if err != nil {
		t.Fatal(err)
	}
	shown := keys(v)
	for _, k := range []string{"entity_type", "gst_registered", "employees_total", "open_notices"} {
		if _, ok := shown[k]; !ok {
			t.Errorf("%s should show before any answer", k)
		}
	}
	for _, k := range []string{"is_subsidiary", "paid_up_capital", "last_agm_date", "employees_by_state", "open_notices_details", "has_lut"} {
		if _, ok := shown[k]; ok {
			t.Errorf("%s should be hidden before its condition is met", k)
		}
	}
	if v.Answered != 0 || v.Total != len(shown) {
		t.Errorf("answered %d of %d, want 0 of %d", v.Answered, v.Total, len(shown))
	}

	v, err = f.s.Save(ctx, f.u, f.compID, answers(map[string]string{
		"entity_type": `"private_limited"`, "employees_total": `25`, "open_notices": `true`,
	}))
	if err != nil {
		t.Fatal(err)
	}
	shown = keys(v)
	for _, k := range []string{"is_subsidiary", "paid_up_capital", "last_agm_date", "employees_by_state", "open_notices_details"} {
		if _, ok := shown[k]; !ok {
			t.Errorf("%s should show once its condition is met", k)
		}
	}
	if v.Answered != 3 {
		t.Errorf("answered = %d, want 3", v.Answered)
	}

	// An LLP has no company-law section.
	v, err = f.s.Save(ctx, f.u, f.compID, answers(map[string]string{"entity_type": `"llp"`}))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := keys(v)["last_agm_date"]; ok {
		t.Error("section F should be hidden for an LLP")
	}
}

func TestAnswersAreCheckedAndStored(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if _, err := f.s.Save(ctx, f.u, f.compID, answers(map[string]string{"entity_type": `"private_limited"`})); err != nil {
		t.Fatal(err)
	}

	v, err := f.s.Save(ctx, f.u, f.compID, answers(map[string]string{
		"turnover_last_year": `"5,00,00,000"`,
		"net_profit":         `"-12,500.50"`,
		"payment_types":      `["rent", "salary", "rent"]`,
		"employees_total":    `12`,
		"employees_by_state": `[{"state": "27", "count": 10}, {"state": "29", "count": 2}]`,
		"pt_lwf_states":      `["27"]`,
		"last_agm_date":      `"2026-09-28"`,
	}))
	if err != nil {
		t.Fatal(err)
	}
	got := keys(v)
	if got["turnover_last_year"] != int64(5000000000) || got["net_profit"] != int64(-1250050) {
		t.Errorf("money: turnover %v, net profit %v; want paise 5000000000 and -1250050", got["turnover_last_year"], got["net_profit"])
	}
	if pt, ok := got["payment_types"].([]string); !ok || len(pt) != 2 || pt[0] != "rent" || pt[1] != "salary" {
		t.Errorf("payment_types = %#v, want [rent salary]", got["payment_types"])
	}

	cases := map[string]string{
		"entity_type":        `"trust"`,
		"gst_registered":     `"yes"`,
		"turnover_last_year": `"-5"`,
		"paid_up_capital":    `"12.345"`,
		"employees_total":    `-1`,
		"last_agm_date":      `"28-09-2026"`,
		"pt_lwf_states":      `["99"]`,
		"employees_by_state": `[{"state": "27", "count": 1}, {"state": "27", "count": 2}]`,
		"payment_types":      `["bribes"]`,
		"no_such_question":   `true`,
		"has_lut":            `true`, // hidden: exports not answered
	}
	for key, val := range cases {
		_, err := f.s.Save(ctx, f.u, f.compID, answers(map[string]string{key: val}))
		var verr onboarding.ValidationError
		if !errors.As(err, &verr) || verr[key] == "" {
			t.Errorf("%s = %s: err = %v, want a ValidationError for %s", key, val, err, key)
		}
	}
}

func TestClearingAndHiddenAnswers(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if _, err := f.s.Save(ctx, f.u, f.compID, answers(map[string]string{
		"open_notices": `true`, "open_notices_details": `"GST notice for 2025-26"`,
	})); err != nil {
		t.Fatal(err)
	}
	// Changing open_notices hides the details; the stored detail is no longer shown or counted.
	v, err := f.s.Save(ctx, f.u, f.compID, answers(map[string]string{"open_notices": `false`}))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := keys(v)["open_notices_details"]; ok || v.Answered != 1 {
		t.Errorf("hidden detail still shown, or answered = %d (want 1)", v.Answered)
	}
	// null clears an answer.
	v, err = f.s.Save(ctx, f.u, f.compID, answers(map[string]string{"open_notices": `null`}))
	if err != nil {
		t.Fatal(err)
	}
	if keys(v)["open_notices"] != nil || v.Answered != 0 {
		t.Errorf("after clearing: %v, answered %d", keys(v)["open_notices"], v.Answered)
	}

	var audited int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity = 'company_answer'`).Scan(&audited); err != nil || audited != 4 {
		t.Errorf("audit rows = %d, %v; want 4 (two answers, one change, one clear)", audited, err)
	}
}

func TestOtherFirmCannotSeeOrAnswer(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if _, err := f.s.Get(ctx, f.other, f.compID); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("Get err = %v", err)
	}
	if _, err := f.s.Save(ctx, f.other, f.compID, answers(map[string]string{"gst_registered": `true`})); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("Save err = %v", err)
	}
}

// Preview shows which questions would appear with unsaved answers, so follow-up questions
// can show before Save. It stores nothing, writes no audit entry, returns the saved answers
// (not the unsaved ones), and leaves out unsaved values that Save would refuse.
func TestPreviewShowsFollowUpsWithoutSaving(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if _, err := f.s.Save(ctx, f.u, f.compID, answers(map[string]string{"gst_registered": `true`})); err != nil {
		t.Fatal(err)
	}

	v, err := f.s.Preview(ctx, f.u, f.compID, answers(map[string]string{
		"entity_type":     `"private_limited"`,
		"open_notices":    `true`,
		"employees_total": `-1`, // refused by Save: left out, so its follow-up stays hidden
		"no_such":         `true`,
	}))
	if err != nil {
		t.Fatal(err)
	}
	shown := keys(v)
	for _, k := range []string{"is_subsidiary", "paid_up_capital", "last_agm_date", "open_notices_details"} {
		if _, ok := shown[k]; !ok {
			t.Errorf("%s should show in the preview", k)
		}
	}
	if _, ok := shown["employees_by_state"]; ok {
		t.Error("employees_by_state shows, but its trigger was an invalid value")
	}
	if shown["entity_type"] != nil || shown["gst_registered"] != true {
		t.Errorf("preview answers = entity %v, gst %v; want the saved answers (nil, true)", shown["entity_type"], shown["gst_registered"])
	}
	if v.Answered != 1 {
		t.Errorf("answered = %d, want 1 (only the saved answer)", v.Answered)
	}

	// Nothing was stored or audited.
	saved, err := f.s.Get(ctx, f.u, f.compID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := keys(saved)["last_agm_date"]; ok || saved.Answered != 1 {
		t.Errorf("preview changed the saved view: answered %d", saved.Answered)
	}
	var audited int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity = 'company_answer'`).Scan(&audited); err != nil || audited != 1 {
		t.Errorf("audit rows = %d, %v; want 1 (the saved answer only)", audited, err)
	}

	// A null in the preview hides what a saved answer showed.
	v, err = f.s.Preview(ctx, f.u, f.compID, answers(map[string]string{"gst_registered": `null`}))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := keys(v)["gst_turnover_above_5cr"]; ok {
		t.Error("GST follow-up still shows after clearing gst_registered in the preview")
	}

	if _, err := f.s.Preview(ctx, f.other, f.compID, answers(map[string]string{"open_notices": `true`})); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("other firm: err = %v", err)
	}
}
