package main

import (
	"regexp"
	"strings"

	"github.com/dependabot/cli/internal/model"
)

var tenantServer = regexp.MustCompile(`(?i)^https://([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.ghe\.com)(?::443)?/?$`)
var credentialLocation = regexp.MustCompile(`(?i)^(?:https://)?([^/?#]+)(/[^?#]*)?(?:[?#].*)?$`)

func automaticPackagesAuth(job *model.Job) bool {
	enabled, present := job.Experiments["automatic_github_packages_auth"]
	if !present || enabled == nil {
		enabled = job.Experiments["automatic-github-packages-auth"]
	}
	return enabled == true
}

func packagesCredential(job *model.Job, actor, token, serverURL string) model.Credential {
	if !automaticPackagesAuth(job) || token == "" {
		return nil
	}
	host := func(registry string) string {
		if match := tenantServer.FindStringSubmatch(serverURL); match != nil {
			return registry + "." + strings.ToLower(match[1])
		}
		if registry == "containers" {
			return "ghcr.io"
		}
		return registry + ".pkg.github.com"
	}
	var typ, location, key string
	switch job.PackageManager {
	case "bundler":
		typ, location, key = "rubygems_server", host("rubygems"), "host"
	case "docker", "docker_compose", "devcontainers":
		typ, location, key = "docker_registry", host("containers"), "registry"
	case "maven", "gradle":
		typ, location, key = "maven_repository", "maven.pkg.github.com", "host"
	case "bun", "npm_and_yarn":
		typ, location, key = "npm_registry", host("npm"), "registry"
	case "nuget":
		typ, location, key = "nuget_feed", host("nuget"), "host"
	default:
		return nil
	}
	for _, cred := range job.CredentialsMetadata {
		if cred["type"] != typ {
			continue
		}
		hostValue, hasHost := cred["host"]
		if hasHost {
			value, ok := hostValue.(string)
			if !ok || !strings.EqualFold(value, location) {
				continue
			}
		}
		hasLocation, matches := hasHost, true
		for _, field := range []string{"url", "registry"} {
			if value, ok := cred[field]; ok {
				hasLocation = true
				raw, _ := value.(string)
				parts := credentialLocation.FindStringSubmatch(raw)
				if parts == nil || (strings.ToLower(parts[1]) != location && strings.ToLower(parts[1]) != location+":443") ||
					strings.Trim(parts[2], "/") != "" {
					matches = false
				}
			}
		}
		if hasLocation && matches {
			return nil
		}
	}
	cred := model.Credential{"type": typ, key: location, "proxy-only": true}
	if typ == "npm_registry" || typ == "rubygems_server" {
		cred["token"] = actor + ":" + token
	} else {
		cred["username"], cred["password"] = actor, token
	}
	return cred
}
