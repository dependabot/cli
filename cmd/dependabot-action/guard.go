package main

import (
	"fmt"
	"io"
)

func shouldRun(getenv func(string) string, output io.Writer) (bool, error) {
	actor, event := getenv("GITHUB_ACTOR"), getenv("GITHUB_EVENT_NAME")
	if actor == "" || event == "" {
		return false, fmt.Errorf("required Actions environment variables missing: GITHUB_ACTOR and GITHUB_EVENT_NAME")
	}
	var reason string
	switch {
	case actor != "dependabot[bot]":
		reason = "This workflow can only be triggered by Dependabot."
	case getenv("GITHUB_TRIGGERING_ACTOR") != "" && getenv("GITHUB_TRIGGERING_ACTOR") != "dependabot[bot]":
		reason = "Dependabot workflows cannot be re-run. Retrigger this update via Dependabot instead."
	case event != "dynamic":
		reason = "Dependabot Updater Action only supports dynamic events."
	default:
		return true, nil
	}
	_, err := fmt.Fprintln(output, "::warning::"+reason)
	return false, err
}
