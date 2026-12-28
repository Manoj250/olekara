package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Manoj250/olekara/libs/go/service/servicetest"
)

func TestEveryBadSettingIsReportedAtOnce(t *testing.T) {
	t.Parallel()
	env := servicetest.Env(map[string]string{"LIMIT": "none", "TTL": "-1h", "EMPTY": ""})
	env.Number("LIMIT", 1)
	env.Duration("TTL", time.Hour)
	env.Text("EMPTY", "fallback")
	env.Text("MISSING", "")

	for _, name := range []string{"LIMIT", "TTL", "EMPTY", "MISSING"} {
		if err := env.Err(); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("err = %v, want it to name %s", err, name)
		}
	}
}

func TestBadValuesStayOutOfTheError(t *testing.T) {
	t.Parallel()
	env := servicetest.Env(map[string]string{"LIMIT": "hunter2"})
	env.Number("LIMIT", 1)

	if strings.Contains(env.Err().Error(), "hunter2") {
		t.Errorf("err = %v, repeats the value", env.Err())
	}
}

func TestSettingsFallBackToTheirDefaults(t *testing.T) {
	t.Parallel()
	env := servicetest.Env(nil)
	number, wait, list := env.Number("A", 3), env.Duration("B", time.Minute), env.List("C", "x,y")

	if number != 3 || wait != time.Minute || len(list) != 2 || env.Err() != nil {
		t.Errorf("got %d, %s, %v, %v", number, wait, list, env.Err())
	}
}
