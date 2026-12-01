package main

import (
	"testing"

	"github.com/dependabot/cli/internal/model"
)

func TestPackagesCredential(t *testing.T) {
	for _, tc := range []struct {
		ecosystem, typ, key, host string
	}{
		{"bundler", "rubygems_server", "host", "rubygems.pkg.github.com"},
		{"docker", "docker_registry", "registry", "ghcr.io"},
		{"docker_compose", "docker_registry", "registry", "ghcr.io"},
		{"devcontainers", "docker_registry", "registry", "ghcr.io"},
		{"maven", "maven_repository", "host", "maven.pkg.github.com"},
		{"gradle", "maven_repository", "host", "maven.pkg.github.com"},
		{"bun", "npm_registry", "registry", "npm.pkg.github.com"},
		{"npm_and_yarn", "npm_registry", "registry", "npm.pkg.github.com"},
		{"nuget", "nuget_feed", "host", "nuget.pkg.github.com"},
	} {
		t.Run(tc.ecosystem, func(t *testing.T) {
			job := &model.Job{PackageManager: tc.ecosystem, Experiments: model.Experiment{"automatic_github_packages_auth": true}}
			cred := packagesCredential(job, "dependabot[bot]", "secret", "")
			if cred["type"] != tc.typ || cred[tc.key] != tc.host || cred["proxy-only"] != true {
				t.Fatalf("unexpected credential: %#v", cred)
			}
			if tc.typ == "npm_registry" || tc.typ == "rubygems_server" {
				if cred["token"] != "dependabot[bot]:secret" {
					t.Fatal("incorrect token credential")
				}
			} else if cred["username"] != "dependabot[bot]" || cred["password"] != "secret" {
				t.Fatal("incorrect password credential")
			}
			metadata, err := credentialsMetadata([]model.Credential{cred})
			if err != nil || len(metadata) != 0 {
				t.Fatal("generated credentials must remain proxy-only")
			}
		})
	}
	for _, tc := range []struct {
		name        string
		experiments model.Experiment
		token       string
		want        bool
	}{
		{"disabled", nil, "secret", false},
		{"missing token", model.Experiment{"automatic_github_packages_auth": true}, "", false},
		{"hyphenated", model.Experiment{"automatic-github-packages-auth": true}, "secret", true},
		{"underscore wins", model.Experiment{"automatic-github-packages-auth": true, "automatic_github_packages_auth": false}, "secret", false},
		{"null fallback", model.Experiment{"automatic-github-packages-auth": true, "automatic_github_packages_auth": nil}, "secret", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			job := &model.Job{PackageManager: "nuget", Experiments: tc.experiments}
			if got := packagesCredential(job, "bot", tc.token, ""); (got != nil) != tc.want {
				t.Fatalf("unexpected generated credential: %#v", got)
			}
		})
	}
}

func TestPackagesCredentialHostScope(t *testing.T) {
	for _, tc := range []struct {
		name string
		cred model.Credential
		want bool
	}{
		{"host-wide", model.Credential{"host": "NPM.PKG.GITHUB.COM"}, false},
		{"URL root", model.Credential{"url": "https://npm.pkg.github.com:443///"}, false},
		{"registry root", model.Credential{"registry": "npm.pkg.github.com/"}, false},
		{"scoped path", model.Credential{"url": "https://npm.pkg.github.com/org"}, true},
		{"dot segments", model.Credential{"url": "https://npm.pkg.github.com/org/.."}, true},
		{"noncanonical port", model.Credential{"registry": "npm.pkg.github.com:0443"}, true},
		{"HTTP", model.Credential{"url": "http://npm.pkg.github.com"}, true},
		{"userinfo", model.Credential{"url": "https://user@npm.pkg.github.com"}, true},
		{"conflicting location", model.Credential{"host": "npm.pkg.github.com", "registry": "other.example"}, true},
		{"missing location", model.Credential{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.cred["type"] = "npm_registry"
			job := &model.Job{PackageManager: "npm_and_yarn", Experiments: model.Experiment{"automatic_github_packages_auth": true}, CredentialsMetadata: []model.Credential{tc.cred}}
			if got := packagesCredential(job, "bot", "secret", ""); (got != nil) != tc.want {
				t.Fatalf("generated = %#v; want credential = %v", got, tc.want)
			}
		})
	}
	for _, tc := range []struct{ server, host string }{
		{"https://TENANT.ghe.com:443/", "npm.tenant.ghe.com"},
		{"https://github.enterprise.example", "npm.pkg.github.com"},
		{"https://tenant.ghe.com.evil.example", "npm.pkg.github.com"},
	} {
		job := &model.Job{PackageManager: "npm_and_yarn", Experiments: model.Experiment{"automatic_github_packages_auth": true}}
		if got := packagesCredential(job, "bot", "secret", tc.server)["registry"]; got != tc.host {
			t.Errorf("%s: host = %v", tc.server, got)
		}
	}
}
