package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestExecutionGuard(t *testing.T) {
	for _, tc := range []struct {
		actor, event, triggering string
		run, failure             bool
	}{
		{"dependabot[bot]", "dynamic", "", true, false},
		{"dependabot[bot]", "dynamic", "dependabot[bot]", true, false},
		{"someone", "dynamic", "", false, false},
		{"dependabot[bot]", "dynamic", "someone", false, false},
		{"dependabot[bot]", "workflow_dispatch", "", false, false},
		{"", "dynamic", "", false, true},
		{"dependabot[bot]", "", "", false, true},
	} {
		t.Run(tc.actor+"/"+tc.event+"/"+tc.triggering, func(t *testing.T) {
			env := map[string]string{"GITHUB_ACTOR": tc.actor, "GITHUB_EVENT_NAME": tc.event, "GITHUB_TRIGGERING_ACTOR": tc.triggering}
			var output bytes.Buffer
			run, err := shouldRun(func(key string) string { return env[key] }, &output)
			if run != tc.run || (err != nil) != tc.failure {
				t.Fatalf("guard = %v, %v", run, err)
			}
			if !run && err == nil && !strings.Contains(output.String(), "::warning::") {
				t.Fatal("ineligible execution did not warn")
			}
		})
	}
}
