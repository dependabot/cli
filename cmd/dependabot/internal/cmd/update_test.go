package cmd

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/dependabot/cli/internal/model"
)

func Test_processInput(t *testing.T) {
	t.Cleanup(func() {
		os.Unsetenv("LOCAL_GITHUB_ACCESS_TOKEN")
		os.Unsetenv("LOCAL_AZURE_ACCESS_TOKEN")
	})
	t.Run("initializes some fields", func(t *testing.T) {
		os.Setenv("LOCAL_GITHUB_ACCESS_TOKEN", "")

		var input model.Input
		processInput(&input, nil)

		if input.Job.ExistingPullRequests == nil {
			t.Error("expected existing pull requests to be initialized")
		}
		if input.Job.IgnoreConditions == nil {
			t.Error("expected ignore conditions to be initialized")
		}
		if input.Job.SecurityAdvisories == nil {
			t.Error("expected security advisories to be initialized")
		}
		if len(input.Credentials) != 0 {
			t.Fatal("expected NO credentials to be added")
		}
	})

	t.Run("adds git_source to credentials when local token is present", func(t *testing.T) {
		var input model.Input
		os.Setenv("LOCAL_GITHUB_ACCESS_TOKEN", "token")

		processInput(&input, nil)

		if len(input.Credentials) != 1 {
			t.Fatal("expected credentials to be added")
		}
		if !reflect.DeepEqual(input.Credentials[0], model.Credential{
			"type":     "git_source",
			"host":     "github.com",
			"username": "x-access-token",
			"password": "$LOCAL_GITHUB_ACCESS_TOKEN",
		}) {
			t.Error("expected credentials to be added")
		}
		if !reflect.DeepEqual(input.Job.CredentialsMetadata[0], model.Credential{
			"type": "git_source",
			"host": "github.com",
		}) {
			t.Error("expected credentials metadata to be added")
		}
	})

	t.Run("adds git_source to credentials with specific hostname when local token is present", func(t *testing.T) {
		var input model.Input
		os.Setenv("LOCAL_GITHUB_ACCESS_TOKEN", "token")
		host := "github.example.com"
		input.Job.Source.Hostname = &host

		processInput(&input, nil)

		if len(input.Credentials) != 1 {
			t.Fatal("expected credentials to be added")
		}
		if !reflect.DeepEqual(input.Credentials[0], model.Credential{
			"type":     "git_source",
			"host":     host,
			"username": "x-access-token",
			"password": "$LOCAL_GITHUB_ACCESS_TOKEN",
		}) {
			t.Error("expected credentials to be added")
		}
		if !reflect.DeepEqual(input.Job.CredentialsMetadata[0], model.Credential{
			"type": "git_source",
			"host": host,
		}) {
			t.Error("expected credentials metadata to be added")
		}
	})

	t.Run("adds metadata when credentials are provided", func(t *testing.T) {
		var input model.Input
		input.Credentials = []model.Credential{
			{
				"type":                   "git_source",
				"host":                   "example.com",
				"registry":               "registry.example.com",
				"url":                    "https://example.com",
				"index-url":              "https://example.com/simple",
				"env-key":                "ENV_KEY",
				"organization":           "example-org",
				"replaces-base":          true,
				"scope":                  "@example",
				"public-key-fingerprint": "fp",
				"public-key":             "pk",
				"repo":                   "example/repo",

				// These values will not propagate to the metadata
				"username":         "username",
				"password":         "password",
				"token":            "token",
				"key":              "key",
				"auth-key":         "auth-key",
				"accessible-repos": []string{"example/repo"},
			},
		}

		processInput(&input, nil)

		if len(input.Job.CredentialsMetadata) != 1 {
			t.Fatal("expected credentials metadata to be added")
		}
		if !reflect.DeepEqual(input.Job.CredentialsMetadata, []model.Credential{{
			"type":                   "git_source",
			"host":                   "example.com",
			"registry":               "registry.example.com",
			"url":                    "https://example.com",
			"index-url":              "https://example.com/simple",
			"env-key":                "ENV_KEY",
			"organization":           "example-org",
			"replaces-base":          true,
			"scope":                  "@example",
			"public-key-fingerprint": "fp",
			"public-key":             "pk",
			"repo":                   "example/repo",
		}}) {
			t.Errorf("unexpected credentials metadata: %#v", input.Job.CredentialsMetadata)
		}
	})

	t.Run("skips jit_access and proxy-only credentials and deduplicates metadata", func(t *testing.T) {
		var input model.Input
		input.Credentials = []model.Credential{
			{
				"type":             "git_source",
				"host":             "github.com",
				"password":         "token-1",
				"accessible-repos": []string{"org/repo-a"},
			},
			{
				"type":             "git_source",
				"host":             "github.com",
				"password":         "token-2",
				"accessible-repos": []string{"org/repo-b", "org/repo-c"},
			},
			{
				"type":            "jit_access",
				"credential-type": "git_source",
				"host":            "github.com",
				"endpoint":        "/update_jobs/1/create_jit_access",
			},
			{
				"type":       "maven_repository",
				"host":       "maven.pkg.github.com",
				"username":   "user",
				"password":   "pass",
				"proxy-only": true,
			},
		}

		processInput(&input, nil)

		if len(input.Credentials) != 4 {
			t.Fatalf("expected proxy credentials to remain intact, got %d", len(input.Credentials))
		}
		expected := []model.Credential{{
			"type": "git_source",
			"host": "github.com",
		}}
		if !reflect.DeepEqual(input.Job.CredentialsMetadata, expected) {
			t.Errorf("expected %#v, got %#v", expected, input.Job.CredentialsMetadata)
		}
	})

	t.Run("derives registry and index-url from url when missing", func(t *testing.T) {
		t.Setenv("LOCAL_GITHUB_ACCESS_TOKEN", "")
		var input model.Input
		input.Credentials = []model.Credential{
			{
				"type":  "npm_registry",
				"url":   "https://NPM.Example.com/org",
				"token": "secret",
			},
			{
				"type":  "npm_registry",
				"url":   "https://npm.pkg.github.com",
				"token": "secret",
			},
			{
				"type":     "docker_registry",
				"url":      "https://ghcr.io/org",
				"password": "secret",
			},
			{
				"type":     "composer_repository",
				"url":      "https://repo.packagist.org/org",
				"password": "secret",
			},
			{
				"type":     "python_index",
				"url":      "https://pypi.example.com/simple",
				"password": "secret",
			},
		}

		processInput(&input, nil)

		expected := []model.Credential{
			{
				"type":     "npm_registry",
				"url":      "https://NPM.Example.com/org",
				"registry": "npm.example.com/org",
			},
			{
				"type":     "npm_registry",
				"url":      "https://npm.pkg.github.com",
				"registry": "npm.pkg.github.com/",
			},
			{
				"type":     "docker_registry",
				"url":      "https://ghcr.io/org",
				"registry": "ghcr.io",
			},
			{
				"type":     "composer_repository",
				"url":      "https://repo.packagist.org/org",
				"registry": "repo.packagist.org",
			},
			{
				"type":      "python_index",
				"url":       "https://pypi.example.com/simple",
				"index-url": "https://pypi.example.com/simple",
			},
		}
		if !reflect.DeepEqual(input.Job.CredentialsMetadata, expected) {
			t.Errorf("expected %#v, got %#v", expected, input.Job.CredentialsMetadata)
		}
	})

	t.Run("add Azure credentials when local token is present", func(t *testing.T) {
		var input = model.Input{
			Job: model.Job{
				PackageManager: "nuget",
				Source: model.Source{
					Repo:      "org/project/_git/repo",
					Directory: "/",
				},
			},
		}
		var flags = UpdateFlags{
			apiUrl: "https://dev.azure.com/org/project/_git/repo",
		}
		os.Unsetenv("LOCAL_GITHUB_ACCESS_TOKEN")
		os.Setenv("LOCAL_AZURE_ACCESS_TOKEN", "token")

		processInput(&input, &flags)

		// Ensure all credentials are either git_source or nuget
		for _, cred := range input.Credentials {
			if cred["type"] != "git_source" && cred["type"] != "nuget_feed" {
				t.Errorf("expected credentials to be either git_source or nuget_feed, got %s", cred["type"])
			}
		}

		// Validate NuGet feeds
		actualNuGetFeedStrings := []string{}
		for _, cred := range input.Credentials {
			if cred["type"] == "nuget_feed" {
				actualNuGetFeedStrings = append(actualNuGetFeedStrings, fmt.Sprintf("%s|%s", cred["host"], cred["password"]))
			}
		}

		expectedNuGetFeeds := []string{
			"org.pkgs.visualstudio.com|$LOCAL_AZURE_ACCESS_TOKEN",
			"pkgs.dev.azure.com|$LOCAL_AZURE_ACCESS_TOKEN",
		}

		assertStringArraysEqual(t, expectedNuGetFeeds, actualNuGetFeedStrings)

		// Validate credentials
		actualCredentialStrings := []string{}
		for _, cred := range input.Credentials {
			if cred["type"] == "git_source" {
				actualCredentialStrings = append(actualCredentialStrings, fmt.Sprintf("%s|%s|%s", cred["host"], cred["username"], cred["password"]))
			}
		}

		expectedGitCredentials := []string{
			"dev.azure.com|org|$LOCAL_AZURE_ACCESS_TOKEN",
			"dev.azure.com|x-access-token|$LOCAL_AZURE_ACCESS_TOKEN",
			"org.visualstudio.com|x-access-token|$LOCAL_AZURE_ACCESS_TOKEN",
		}

		assertStringArraysEqual(t, expectedGitCredentials, actualCredentialStrings)

		// Validate credentials metadata
		credentialsMetadataHosts := map[string]string{}
		for _, cred := range input.Job.CredentialsMetadata {
			if cred["type"] == "git_source" {
				// dedup hosts with a map
				credentialsMetadataHosts[fmt.Sprintf("%s", cred["host"])] = ""
			}
		}

		actualCredentialsMetadataHosts := make([]string, 0, len(credentialsMetadataHosts))
		for host := range credentialsMetadataHosts {
			actualCredentialsMetadataHosts = append(actualCredentialsMetadataHosts, host)
		}

		expectedGitCredentalsMetadataHosts := []string{
			"dev.azure.com",
			"org.visualstudio.com",
		}

		assertStringArraysEqual(t, expectedGitCredentalsMetadataHosts, actualCredentialsMetadataHosts)
	})

	t.Run("add Azure Artifacts credentials for cargo when local token is present", func(t *testing.T) {
		var input = model.Input{
			Job: model.Job{
				PackageManager: "cargo",
				Source: model.Source{
					Repo:      "org/project/_git/repo",
					Directory: "/",
				},
			},
		}
		var flags = UpdateFlags{
			apiUrl: "https://dev.azure.com/org/project/_git/repo",
		}
		os.Unsetenv("LOCAL_GITHUB_ACCESS_TOKEN")
		os.Setenv("LOCAL_AZURE_ACCESS_TOKEN", "token")

		processInput(&input, &flags)

		// Ensure cargo_registry credentials are added for Azure Artifacts hosts
		actualCargoRegistryStrings := []string{}
		for _, cred := range input.Credentials {
			if cred["type"] == "cargo_registry" {
				actualCargoRegistryStrings = append(actualCargoRegistryStrings, fmt.Sprintf("%s|%s", cred["host"], cred["password"]))
			}
		}

		expectedCargoRegistries := []string{
			"org.pkgs.visualstudio.com|$LOCAL_AZURE_ACCESS_TOKEN",
			"pkgs.dev.azure.com|$LOCAL_AZURE_ACCESS_TOKEN",
		}

		assertStringArraysEqual(t, expectedCargoRegistries, actualCargoRegistryStrings)
	})
}

func assertStringArraysEqual(t *testing.T, expected, actual []string) {
	sort.Strings(expected)
	sort.Strings(actual)

	if !reflect.DeepEqual(expected, actual) {
		t.Errorf("expected strings to be\n\t%v\n got\n\t%v", expected, actual)
	}
}

func Test_extractInput(t *testing.T) {
	t.Run("test arguments", func(t *testing.T) {
		cmd := NewUpdateCommand()
		if err := cmd.ParseFlags([]string{"go_modules", "dependabot/cli"}); err != nil {
			t.Fatal(err)
		}
		input, err := extractInput(cmd, &UpdateFlags{})
		if err != nil {
			t.Fatal(err)
		}
		if input.Job.PackageManager != "go_modules" {
			t.Errorf("expected package manager to be go_modules, got %s", input.Job.PackageManager)
		}
		if input.Job.Source.Repo != "dependabot/cli" {
			t.Errorf("expected repo to be dependabot/cli, got %s", input.Job.Source.Repo)
		}
	})
	t.Run("test arguments with https URL", func(t *testing.T) {
		cmd := NewUpdateCommand()
		if err := cmd.ParseFlags([]string{"go_modules", "https://example.com/org/repo.git"}); err != nil {
			t.Fatal(err)
		}
		input, err := extractInput(cmd, &UpdateFlags{})
		if err != nil {
			t.Fatal(err)
		}
		if input.Job.PackageManager != "go_modules" {
			t.Errorf("expected package manager to be go_modules, got %s", input.Job.PackageManager)
		}
		if input.Job.Source.Repo != "org/repo" {
			t.Errorf("expected repo to be dependabot/cli, got %s", input.Job.Source.Repo)
		}
		if *input.Job.Source.Hostname != "example.com" {
			t.Errorf("expected hostname to be example.com, got %s", *input.Job.Source.Hostname)
		}
		if *input.Job.Source.APIEndpoint != "https://example.com/api/v3" {
			t.Errorf("unexpected API Endpoint %s", *input.Job.Source.APIEndpoint)
		}
	})
	t.Run("test arguments with git ssh", func(t *testing.T) {
		cmd := NewUpdateCommand()
		if err := cmd.ParseFlags([]string{"go_modules", "user@example.com:org/repo.git"}); err != nil {
			t.Fatal(err)
		}
		input, err := extractInput(cmd, &UpdateFlags{})
		if err != nil {
			t.Fatal(err)
		}
		if input.Job.PackageManager != "go_modules" {
			t.Errorf("expected package manager to be go_modules, got %s", input.Job.PackageManager)
		}
		if input.Job.Source.Repo != "org/repo" {
			t.Errorf("expected repo to be dependabot/cli, got %s", input.Job.Source.Repo)
		}
		if *input.Job.Source.Hostname != "example.com" {
			t.Errorf("expected hostname to be example.com, got %s", *input.Job.Source.Hostname)
		}
		if *input.Job.Source.APIEndpoint != "https://example.com/api/v3" {
			t.Errorf("unexpected API Endpoint %s", *input.Job.Source.APIEndpoint)
		}
	})
	t.Run("test file", func(t *testing.T) {
		cmd := NewUpdateCommand()
		input, err := extractInput(cmd, &UpdateFlags{
			SharedFlags: SharedFlags{
				// The working directory is cmd/dependabot/internal/cmd
				file: "../../../../testdata/basic.yml",
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if input.Job.PackageManager != "go_modules" {
			t.Errorf("expected package manager to be go_modules, got %s", input.Job.PackageManager)
		}
	})
	t.Run("test server", func(t *testing.T) {
		go func() {
			// Retry the calls in case the server takes a bit to start up.
			for range 10 {
				body := strings.NewReader(`{"job":{"package-manager":"go_modules"}}`)
				req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "http://127.0.0.1:8080", body)
				if err != nil {
					return
				}
				req.Header.Set("Content-Type", "application/json")
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					time.Sleep(10 * time.Millisecond)
				} else {
					resp.Body.Close()
					return
				}
			}
		}()

		cmd := NewUpdateCommand()
		input, err := extractInput(cmd, &UpdateFlags{
			inputServerPort: 8080,
		})
		if err != nil {
			t.Fatal(err)
		}
		if input.Job.PackageManager != "go_modules" {
			t.Errorf("expected package manager to be go_modules, got %s", input.Job.PackageManager)
		}
	})
	t.Run("test stdin", func(t *testing.T) {
		tmp, err := os.CreateTemp("", "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Remove(tmp.Name()) })

		_, err = tmp.WriteString(`{"job":{"package-manager":"go_modules"}}`)
		if err != nil {
			t.Fatal(err)
		}
		tmp.Close()

		// This test changes os.Stdin, which contains global state, so ensure we reset it after the test
		originalStdIn := os.Stdin
		t.Cleanup(func() { os.Stdin = originalStdIn })
		os.Stdin, err = os.Open(tmp.Name())
		if err != nil {
			t.Fatal(err)
		}

		cmd := NewUpdateCommand()
		input, err := extractInput(cmd, &UpdateFlags{})
		if err != nil {
			t.Fatal(err)
		}
		if input.Job.PackageManager != "go_modules" {
			t.Errorf("expected package manager to be go_modules, got %s", input.Job.PackageManager)
		}
	})
	t.Run("test too many input types", func(t *testing.T) {
		cmd := NewUpdateCommand()
		if err := cmd.ParseFlags([]string{"go_modules", "-f", "basic.yml"}); err != nil {
			t.Fatal(err)
		}
		_, err := extractInput(cmd, &UpdateFlags{})
		if err == nil {
			t.Errorf("expected error, got nil")
		}
	})
}
