package forms

import (
	"encoding/json"
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

func TestAmountAndRateAreWrittenFromDigits(t *testing.T) {
	js, err := json.Marshal(map[string]any{"a": Amount(123456), "b": Amount(-5), "c": Amount(0), "r": Rate(1800), "q": Rate(25)})
	if err != nil || string(js) != `{"a":1234.56,"b":-0.05,"c":0.00,"q":0.25,"r":18}` {
		t.Errorf("json = %s, %v", js, err)
	}
}

func TestDeriveNeedsEveryInput(t *testing.T) {
	fields := []Field{
		{Key: "a", Paise: P(500)},
		{Key: "b"},
		{Key: "c", Inputs: []string{"a", "-b"}},
	}
	Derive(fields)
	if fields[2].Paise != nil {
		t.Errorf("c = %v with b blank, want blank", *fields[2].Paise)
	}
	fields[1].Paise = P(money.Paise(200))
	if changed := Derive(fields); len(changed) != 1 || *fields[2].Paise != 300 {
		t.Errorf("c = %v, changed %v", fields[2].Paise, changed)
	}
}
