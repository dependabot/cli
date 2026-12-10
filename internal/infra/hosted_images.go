package infra

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/client"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

type ImageError struct{ Err error }

func (e *ImageError) Error() string { return e.Err.Error() }
func (e *ImageError) Unwrap() error { return e.Err }

// ImageOptions opts hosted jobs into cache-first pulls and rate-limit retries.
type ImageOptions struct {
	OnPull func(context.Context, string)
}

func prepareRunImages(ctx context.Context, cli *client.Client, params *RunParams) error {
	requestedProxyImage, requestedUpdaterImage := params.ProxyImage, params.UpdaterImage
	requestedCollectorImage := params.CollectorImage
	pullProtectedImage := func(ctx context.Context, cli *client.Client, imageName, _ string) error {
		return pullImage(ctx, cli, imageName)
	}
	if params.SkipImageVerification {
		log.Println("WARNING: updater, proxy, and OpenTelemetry collector image verification is disabled. Only run trusted development images.")
	} else {
		verify := func() error { return verifyImages(ctx, cli, params, newImageVerifier) }
		var err error
		if params.ImageOptions != nil {
			err = retryImagePull(ctx, verify, waitForImageRetry)
		} else {
			err = verify()
		}
		if err != nil {
			return err
		}
		pullProtectedImage = pullVerifiedImage
	}
	if !params.PullImages {
		return nil
	}
	pull := func(imageName, requestedImage string) error {
		fn := func() error { return pullProtectedImage(ctx, cli, imageName, requestedImage) }
		if params.ImageOptions != nil {
			var cached func() error
			if !params.SkipImageVerification {
				cached = fn
			}
			return hostedPull(ctx, cli, params.ImageOptions, imageName, fn, cached)
		}
		return fn()
	}
	if params.ImageOptions != nil {
		if err := pull(params.UpdaterImage, requestedUpdaterImage); err != nil {
			return err
		}
	}
	if err := pull(params.ProxyImage, requestedProxyImage); err != nil {
		return err
	}
	if params.CollectorConfigPath != "" {
		if err := pull(params.CollectorImage, requestedCollectorImage); err != nil {
			return fmt.Errorf("failed to pull OpenTelemetry collector image: %w", err)
		}
	}
	if params.ImageOptions == nil {
		if err := pull(params.UpdaterImage, requestedUpdaterImage); err != nil {
			return err
		}
	}
	if params.Job.UseCaseInsensitiveFileSystem() {
		return pullImage(ctx, cli, params.StorageImage)
	}
	return nil
}

func hostedPull(ctx context.Context, cli *client.Client, options *ImageOptions, imageName string, pull, cached func() error) error {
	if _, err := cli.ImageInspect(ctx, imageName); err == nil {
		if cached != nil {
			return cached()
		}
		return nil
	} else if !errdefs.IsNotFound(err) {
		return err
	}
	return retryImagePull(ctx, func() error {
		if options.OnPull != nil {
			options.OnPull(ctx, imageName)
		}
		return pull()
	}, waitForImageRetry)
}

func waitForImageRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func retryImagePull(ctx context.Context, pull func() error, sleep func(context.Context, time.Duration) error) error {
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := pull()
		if err == nil || attempt == 4 || !imageRateLimited(err) {
			return err
		}
		base := 10 * time.Second * time.Duration(1<<attempt)
		if err := sleep(ctx, base/2+time.Duration(rand.Int64N(int64(base)))); err != nil {
			return errors.Join(ctx.Err(), err)
		}
	}

}

func imageRateLimited(err error) bool {
	var registryError *transport.Error
	if errors.As(err, &registryError) && registryError.StatusCode == 429 {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "too many requests") || strings.Contains(message, "toomanyrequests")
}
