package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dependabot/cli/internal/infra"
	"github.com/dependabot/cli/internal/model"
)

func TestHostedImageFallback(t *testing.T) {
	for _, tc := range []struct {
		name        string
		experiments model.Experiment
		failure     error
		wantCalls   int
		wantFailure bool
	}{
		{"primary success", nil, nil, 1, false},
		{"primary image failure", nil, &infra.ImageError{Err: errors.New("pull failed")}, 1, true},
		{"fallback", model.Experiment{"azure-registry-backup": true}, &infra.ImageError{Err: errors.New("pull failed")}, 2, false},
		{"skip primary", model.Experiment{"disable-ghcr-pull": true, "azure-registry-backup": true}, nil, 1, false},
		{"no sources", model.Experiment{"disable-ghcr-pull": true}, nil, 0, true},
		{"never replay updater", model.Experiment{"azure-registry-backup": true}, errors.New("updater failed"), 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			params := infra.RunParams{Job: &model.Job{PackageManager: "nuget", Experiments: tc.experiments}, PullImages: true}
			if err := selectHostedImages(&params); err != nil {
				t.Fatal(err)
			}
			calls := 0
			err := runWithImageFallback(t.Context(), params, func(_ context.Context, actual infra.RunParams) error {
				calls++
				mirrored := strings.HasPrefix(actual.UpdaterImage, "dependabot-acr-apim-production.azure-api.net/ghcr.io/")
				wantMirror := calls == 2 || tc.experiments["disable-ghcr-pull"] == true
				if mirrored != wantMirror || strings.Contains(actual.ProxyImage, "azure-api.net/") != wantMirror {
					t.Fatalf("incorrect source selection: %s, %s", actual.UpdaterImage, actual.ProxyImage)
				}
				if actual.SkipImageVerification {
					t.Fatal("fallback disabled image verification")
				}
				if calls == 1 && !mirrored {
					return tc.failure
				}
				return nil
			})
			if calls != tc.wantCalls || (err != nil) != tc.wantFailure {
				t.Fatalf("calls=%d, error=%v", calls, err)
			}
		})
	}
}

func TestImageFallbackSharesExecutionDeadline(t *testing.T) {
	params := infra.RunParams{
		Job:        &model.Job{PackageManager: "nuget", Experiments: model.Experiment{"azure-registry-backup": true}},
		PullImages: true, Timeout: time.Millisecond,
	}
	selectHostedImages(&params)
	calls := 0
	err := runWithImageFallback(t.Context(), params, func(ctx context.Context, _ infra.RunParams) error {
		calls++
		<-ctx.Done()
		return &infra.ImageError{Err: ctx.Err()}
	})
	if calls != 1 || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline reset for fallback: calls=%d, error=%v", calls, err)
	}
}

func TestImageFallbackDoesNotRerunUpdater(t *testing.T) {
	for _, tc := range []struct {
		name        string
		pull        bool
		err         error
		experiments map[string]any
	}{
		{name: "updater failure", pull: true, err: errors.New("updater failed"), experiments: map[string]any{"azure-registry-backup": true}},
		{name: "cache-only failure", err: &infra.ImageError{Err: errors.New("missing cached image")}, experiments: map[string]any{"azure-registry-backup": true}},
		{name: "fallback disabled", pull: true, err: &infra.ImageError{Err: errors.New("pull failed")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			params := infra.RunParams{Job: &model.Job{PackageManager: "nuget", Experiments: tc.experiments}, PullImages: tc.pull}
			selectHostedImages(&params)
			calls := 0
			err := runWithImageFallback(t.Context(), params, func(context.Context, infra.RunParams) error {
				calls++
				return tc.err
			})
			if calls != 1 || !errors.Is(err, tc.err) {
				t.Fatalf("calls=%d, error=%v", calls, err)
			}
		})
	}
}

func TestHostedImageSelection(t *testing.T) {
	for _, ecosystem := range []string{"npm_and_yarn", "nuget", "docker_compose", "sbt", "apm"} {
		params := infra.RunParams{Job: &model.Job{PackageManager: ecosystem}}
		if err := selectHostedImages(&params); err != nil || !strings.Contains(params.UpdaterImage, "@sha256:") || !strings.Contains(params.ProxyImage, "@sha256:") {
			t.Fatalf("%s: pinned image selection failed: %+v, %v", ecosystem, params, err)
		}
	}
	params := infra.RunParams{Job: &model.Job{PackageManager: "unknown"}}
	if err := selectHostedImages(&params); err == nil {
		t.Fatal("unknown ecosystem silently selected an image")
	}
	params.UpdaterImage = "ghcr.io/custom/updater:override"
	params.ProxyImage = "ghcr.io/custom/proxy:override"
	if err := selectHostedImages(&params); err != nil || params.UpdaterImage != "ghcr.io/custom/updater:override" {
		t.Fatal("explicit image overrides changed")
	}
	params.PullImages = true
	params.UpdaterImage = "untrusted.example/updater:latest"
	err := runWithAllowedImages(t.Context(), params, func(context.Context, infra.RunParams) error {
		t.Fatal("runner invoked for disallowed registry")
		return nil
	})
	if err == nil {
		t.Fatal("disallowed registry accepted")
	}
}
