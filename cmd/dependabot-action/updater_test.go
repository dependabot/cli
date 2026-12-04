package main

import (
	"slices"
	"testing"
)

func TestActionUpdaterDefaults(t *testing.T) {
	for _, tc := range []struct {
		name, connectivity, fips string
		fipsSet                  bool
	}{
		{name: "defaults"},
		{name: "explicit values", connectivity: "0", fips: "0", fipsSet: true},
		{name: "explicit empty FIPS", fipsSet: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"DEPENDABOT_ENABLE_CONNECTIVITY_CHECK": tc.connectivity}
			if tc.fipsSet {
				env["OPENSSL_FORCE_FIPS_MODE"] = tc.fips
			}
			options := actionUpdaterOptions("ghcr.io/dependabot/updater:v1@sha256:abc", func(key string) string { return env[key] },
				func(key string) (string, bool) { v, ok := env[key]; return v, ok })
			connectivity := tc.connectivity
			if connectivity == "" {
				connectivity = "1"
			}
			if options.Memory != 8<<30 {
				t.Fatal("incorrect hosted memory limit")
			}
			for _, entry := range []string{"DEPENDABOT_OPEN_TIMEOUT_IN_SECONDS=15", "NODE_OPTIONS=--max-old-space-size=4096",
				"ENABLE_CONNECTIVITY_CHECK=" + connectivity, "DEPENDABOT_UPDATER_SHA=abc"} {
				if !slices.Contains(options.Environment, entry) {
					t.Errorf("missing default %s", entry)
				}
			}
			if slices.Contains(options.Environment, "OPENSSL_FORCE_FIPS_MODE="+tc.fips) != tc.fipsSet {
				t.Fatal("FIPS must be passed only when explicitly set")
			}
		})
	}
}
