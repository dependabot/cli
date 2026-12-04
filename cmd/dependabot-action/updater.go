package main

import (
	"strings"

	"github.com/dependabot/cli/internal/infra"
)

func actionUpdaterOptions(image string, getenv func(string) string, lookupEnv func(string) (string, bool)) *infra.UpdaterOptions {
	connectivity := getenv("DEPENDABOT_ENABLE_CONNECTIVITY_CHECK")
	if connectivity == "" {
		connectivity = "1"
	}
	options := &infra.UpdaterOptions{
		Memory:      8 * 1024 * 1024 * 1024,
		SummaryPath: getenv("GITHUB_STEP_SUMMARY"),
		Environment: []string{
			"DEPENDABOT_OPEN_TIMEOUT_IN_SECONDS=15", "ENABLE_CONNECTIVITY_CHECK=" + connectivity,
			"NODE_OPTIONS=--max-old-space-size=4096",
			"UPDATER_ONE_CONTAINER=1",
			"DEPENDABOT_OUTPUT_PATH=/home/dependabot/dependabot-updater/output/output.json",
		},
	}
	if index := strings.LastIndex(image, ":"); index >= 0 {
		options.Environment = append(options.Environment, "DEPENDABOT_UPDATER_SHA="+image[index+1:])
	}
	if fips, ok := lookupEnv("OPENSSL_FORCE_FIPS_MODE"); ok {
		options.Environment = append(options.Environment, "OPENSSL_FORCE_FIPS_MODE="+fips)
	}
	return options
}
