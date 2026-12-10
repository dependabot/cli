package infra

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHostedPullValidatesCachedImage(t *testing.T) {
	cli := newTestDockerClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, map[string]string{"Id": "cached"})
	}))
	validationError := errors.New("cached image digest mismatch")
	err := hostedPull(t.Context(), cli, &ImageOptions{OnPull: func(context.Context, string) {
		t.Error("cached validation emitted pull metrics")
	}}, "ghcr.io/org/updater:tag", func() error {
		t.Error("cached image triggered a download")
		return nil
	}, func() error { return validationError })
	if !errors.Is(err, validationError) {
		t.Fatalf("cached validation failure ignored: %v", err)
	}
}

func TestRetryImagePullCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	attempts := 0
	err := retryImagePull(ctx, func() error {
		attempts++
		return errors.New("429 Too Many Requests")
	}, func(ctx context.Context, delay time.Duration) error {
		cancel()
		return waitForImageRetry(ctx, delay)
	})
	if !errors.Is(err, context.Canceled) || attempts != 1 {
		t.Fatalf("canceled retry: attempts=%d error=%v", attempts, err)
	}
}

func TestRetryImagePull(t *testing.T) {
	for _, tc := range []struct {
		name, failure  string
		failures, want int
	}{
		{"rate limit recovery", "429 Too Many Requests", 2, 3},
		{"rate limit exhaustion", "too many requests", 9, 5},
		{"nonretryable", "unauthorized", 9, 1},
		{"digest is not status", "sha256:abc429def: unauthorized", 9, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attempts, sleeps := 0, 0
			err := retryImagePull(t.Context(), func() error {
				attempts++
				if attempts <= tc.failures {
					return errors.New(tc.failure)
				}
				return nil
			}, func(_ context.Context, delay time.Duration) error {
				base := 10 * time.Second * time.Duration(1<<sleeps)
				if delay < base/2 || delay >= base+base/2 {
					t.Errorf("backoff outside jitter range: %v", delay)
				}
				sleeps++
				return nil
			})
			if attempts != tc.want || sleeps != attempts-1 || (err != nil) != (tc.failures >= tc.want) {
				t.Fatalf("attempts=%d, sleeps=%d, error=%v", attempts, sleeps, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := retryImagePull(ctx, func() error { t.Fatal("canceled pull invoked"); return nil },
		func(context.Context, time.Duration) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}

func TestHostedPullCacheAndMetrics(t *testing.T) {
	for _, cached := range []bool{false, true} {
		t.Run(fmt.Sprint(cached), func(t *testing.T) {
			cli := newTestDockerClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/json") {
					t.Fatalf("unexpected request %s", r.URL)
				}
				if cached {
					writeJSON(t, w, map[string]string{"Id": "cached"})
				} else {
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			pulls, metrics := 0, 0
			err := hostedPull(t.Context(), cli, &ImageOptions{OnPull: func(context.Context, string) { metrics++ }},
				"ghcr.io/org/updater:tag", func() error { pulls++; return nil }, nil)
			want := 1
			if cached {
				want = 0
			}
			if err != nil || pulls != want || metrics != want {
				t.Fatalf("pulls=%d metrics=%d error=%v", pulls, metrics, err)
			}
		})
	}
}
