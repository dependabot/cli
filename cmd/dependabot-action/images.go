package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/dependabot/cli/internal/infra"
	"github.com/google/go-containerregistry/pkg/name"
)

// Keep action defaults in sync with github/dependabot-action's docker/containers.json.
//
//go:embed images.json
var pinnedImagesJSON []byte

func pinnedImages() map[string]string {
	var images map[string]string
	if err := json.Unmarshal(pinnedImagesJSON, &images); err != nil {
		panic(err)
	}
	return images
}

func selectHostedImages(params *infra.RunParams) error {
	pins := pinnedImages()
	if params.UpdaterImage == "" {
		params.UpdaterImage = pins[params.Job.PackageManager]
	}
	if params.ProxyImage == "" {
		params.ProxyImage = pins["proxy"]
	}
	if params.UpdaterImage == "" {
		return &infra.ImageError{Err: fmt.Errorf("no updater image configured for package manager %q in this action revision", params.Job.PackageManager)}
	}
	return nil
}

func runWithImageFallback(ctx context.Context, params infra.RunParams, runner func(context.Context, infra.RunParams) error) error {
	if params.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, params.Timeout)
		defer cancel()
	}
	experiments := params.Job.Experiments
	var err error = &infra.ImageError{Err: errors.New("no image source was configured")}
	if !params.PullImages || experiments["disable-ghcr-pull"] != true {
		err = runWithAllowedImages(ctx, params, runner)
	}
	var imageErr *infra.ImageError
	if err == nil || !params.PullImages || !errors.As(err, &imageErr) || experiments["azure-registry-backup"] != true || ctx.Err() != nil {
		return err
	}
	const mirror = "dependabot-acr-apim-production.azure-api.net/"
	params.UpdaterImage = mirror + params.UpdaterImage
	params.ProxyImage = mirror + params.ProxyImage
	return runWithAllowedImages(ctx, params, runner)
}

func runWithAllowedImages(ctx context.Context, params infra.RunParams, runner func(context.Context, infra.RunParams) error) error {
	if params.PullImages {
		for _, image := range []string{params.UpdaterImage, params.ProxyImage} {
			ref, err := name.ParseReference(image)
			if err != nil {
				return &infra.ImageError{Err: fmt.Errorf("invalid image reference: %w", err)}
			}
			registry := ref.Context().RegistryStr()
			if registry != "ghcr.io" && registry != "docker.pkg.github.com" &&
				!strings.HasSuffix(registry, ".azure-api.net") {
				return &infra.ImageError{Err: fmt.Errorf("image registry %q is not an allowed hosted image source", registry)}
			}
		}
	}
	return runner(ctx, params)
}
