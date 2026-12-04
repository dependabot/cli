package infra

import (
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendUpdaterSummary(t *testing.T) {
	for _, tc := range []struct {
		name, content, want string
		status              int
		malformed, disabled bool
	}{
		{name: "appends successful summary", content: "summary\n", want: "before\nsummary\n"},
		{name: "older image", status: http.StatusNotFound, want: "before\n"},
		{name: "empty summary", want: "before\n"},
		{name: "malformed archive", malformed: true, want: "before\n"},
		{name: "oversized summary", content: strings.Repeat("x", (1<<20)+1), want: "before\n"},
		{name: "disabled", disabled: true, want: "before\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			destination := filepath.Join(t.TempDir(), "summary.md")
			if err := os.WriteFile(destination, []byte("before\n"), 0600); err != nil {
				t.Fatal(err)
			}
			cli := newTestDockerClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Docker-Container-Path-Stat", base64.StdEncoding.EncodeToString([]byte(`{"name":"summary.md"}`)))
				if tc.disabled {
					t.Error("disabled summary contacted Docker")
				}
				if r.URL.Path != "/v1.44/containers/updater/archive" ||
					r.URL.Query().Get("path") != "/home/dependabot/dependabot-updater/output/summary.md" {
					t.Errorf("unexpected summary request: %s", r.URL)
				}
				if tc.status != 0 {
					w.WriteHeader(tc.status)
					return
				}
				if tc.malformed {
					io.WriteString(w, "not a tar archive")
					return
				}
				w.Header().Set("Content-Type", "application/x-tar")
				archive, err := tarball("summary.md", tc.content)
				if err != nil {
					t.Error(err)
					return
				}
				io.Copy(w, archive)
			}))
			target := destination
			if tc.disabled {
				target = ""
			}
			appendUpdaterSummary(t.Context(), cli, "updater", target)
			got, err := os.ReadFile(destination)
			if err != nil || string(got) != tc.want {
				t.Fatalf("summary=%q, error=%v", got, err)
			}
		})
	}
}
