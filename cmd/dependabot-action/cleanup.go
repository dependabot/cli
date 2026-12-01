package main

import (
	"context"
	"fmt"
	"io"
	"sort"

	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/client"
	"github.com/google/go-containerregistry/pkg/name"
)

func cleanupAction(ctx context.Context, getenv func(string) string, output io.Writer) {
	if getenv("DEPENDABOT_DISABLE_CLEANUP") == "1" {
		return
	}
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		fmt.Fprintln(output, "::warning::Could not create Docker cleanup client")
		return
	}
	defer cli.Close()
	cleanupDocker(ctx, cli, pinnedImages(), output)
}

func cleanupDocker(ctx context.Context, cli *client.Client, pins map[string]string, output io.Writer) {
	attempt := func(description string, err error) {
		if err != nil {
			fmt.Fprintln(output, "::warning::"+escapeCommand("Error "+description+": "+err.Error()))
		}
	}
	cutoff := filters.NewArgs(filters.Arg("until", "24h"))
	_, err := cli.NetworksPrune(ctx, cutoff)
	attempt("pruning old networks", err)
	_, err = cli.ContainersPrune(ctx, cutoff)
	attempt("pruning old containers", err)
	keys := make([]string, 0, len(pins))
	for key := range pins {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		current, err := name.ParseReference(pins[key])
		if err != nil {
			attempt("parsing managed image", err)
			continue
		}
		images, err := cli.ImageList(ctx, image.ListOptions{
			Filters: filters.NewArgs(filters.Arg("reference", current.Context().Name())),
		})
		if err != nil {
			attempt("listing managed images", err)
			continue
		}
		for _, cached := range images {
			matches := false
			refs := cached.RepoTags
			if _, pinned := current.(name.Digest); pinned {
				refs = cached.RepoDigests
			}
			for _, ref := range refs {
				if ref == current.Name() {
					matches = true
					break
				}
			}
			if !matches {
				_, err := cli.ImageRemove(ctx, cached.ID, image.RemoveOptions{})
				attempt("removing outdated managed image", err)
			}
		}
	}
}
