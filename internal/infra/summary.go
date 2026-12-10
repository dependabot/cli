package infra

import (
	"archive/tar"
	"context"
	"io"
	"log"
	"os"

	"github.com/docker/docker/client"
)

func appendUpdaterSummary(ctx context.Context, cli *client.Client, containerID, destination string) {
	if destination == "" {
		return
	}
	stream, _, err := cli.CopyFromContainer(ctx, containerID, "/home/dependabot/dependabot-updater/output/summary.md")
	if err != nil {
		return
	}
	defer stream.Close()
	reader := tar.NewReader(stream)
	header, err := reader.Next()
	if err != nil || !header.FileInfo().Mode().IsRegular() {
		return
	}
	// Match Actions' per-step summary limit without buffering unbounded updater output.
	const maxSummarySize = 1 << 20
	content, err := io.ReadAll(io.LimitReader(reader, maxSummarySize+1))
	if err != nil || len(content) == 0 || len(content) > maxSummarySize {
		return
	}
	file, err := os.OpenFile(destination, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		log.Printf("could not append updater job summary: %v", err)
		return
	}
	defer file.Close()
	if _, err := file.Write(content); err != nil {
		log.Printf("could not append updater job summary: %v", err)
	}
}
