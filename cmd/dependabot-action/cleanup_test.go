package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/client"
)

func TestCleanupDocker(t *testing.T) {
	for _, pinned := range []bool{false, true} {
		t.Run(fmt.Sprint(pinned), func(t *testing.T) {
			removed := []string{}
			pruned := []string{}
			ref := "ghcr.io/dependabot/proxy:v1"
			current := map[string]any{"Id": "current", "RepoTags": []string{ref}}
			if pinned {
				ref += "@sha256:" + strings.Repeat("a", 64)
				current["RepoDigests"] = []string{"ghcr.io/dependabot/proxy@sha256:" + strings.Repeat("a", 64)}
				current["RepoTags"] = []string{"other-tag"}
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.HasSuffix(r.URL.Path, "/prune"):
					args, err := filters.FromJSON(r.URL.Query().Get("filters"))
					if err != nil || len(args.Get("until")) != 1 || args.Get("until")[0] != "24h" {
						t.Errorf("missing stale-resource cutoff: %s", r.URL)
					}
					pruned = append(pruned, r.URL.Path)
					// A failed prune must not prevent subsequent housekeeping.
					if strings.Contains(r.URL.Path, "networks") {
						w.WriteHeader(http.StatusInternalServerError)
						fmt.Fprint(w, `{"message":"prune failed"}`)
					} else {
						fmt.Fprint(w, `{}`)
					}
				case strings.HasSuffix(r.URL.Path, "/images/json"):
					if !strings.Contains(r.URL.Query().Get("filters"), "ghcr.io/dependabot/proxy") {
						t.Error("image cleanup was not restricted to the managed repository")
					}
					json.NewEncoder(w).Encode([]any{current, map[string]any{"Id": "old", "RepoTags": []string{"ghcr.io/dependabot/proxy:old"}}})
				case r.Method == http.MethodDelete:
					if r.URL.Query().Get("force") == "1" || r.URL.Query().Get("force") == "true" {
						t.Error("cleanup must not force image deletion")
					}
					removed = append(removed, r.URL.Path)
					fmt.Fprint(w, `[]`)
				default:
					t.Errorf("unexpected cleanup request: %s %s", r.Method, r.URL)
				}
			}))
			defer server.Close()
			cli, err := client.NewClientWithOpts(client.WithHost(server.URL), client.WithVersion("1.44"))
			if err != nil {
				t.Fatal(err)
			}
			defer cli.Close()
			var output bytes.Buffer
			cleanupDocker(t.Context(), cli, map[string]string{"proxy": ref}, &output)
			if len(pruned) != 2 || !reflect.DeepEqual(removed, []string{"/v1.44/images/old"}) || !strings.Contains(output.String(), "::warning::") {
				t.Fatalf("pruned=%v removed=%v output=%s", pruned, removed, output.String())
			}
		})
	}
}

func TestCleanupDisabled(t *testing.T) {
	t.Setenv("DOCKER_HOST", "invalid://must-not-connect")
	var output bytes.Buffer
	cleanupAction(t.Context(), func(string) string { return "1" }, &output)
	if output.Len() != 0 {
		t.Fatalf("disabled cleanup contacted Docker: %s", output.String())
	}
}
