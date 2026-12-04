package buildengine

import (
	"context"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/client"

	"platform-api/internal/domain"
)

// buildImagePrefix is the repository every build's images are tagged under.
const buildImagePrefix = "platform-build/"

// buildCacheKeptFor is how long unused build cache is kept for the next
// build of the same thing.
const buildCacheKeptFor = 7 * 24 * time.Hour

// ListBuildImages lists the images builds made, one entry per tag.
func (e *DockerEngine) ListBuildImages(ctx context.Context) ([]domain.BuildImage, error) {
	list, err := e.cli.ImageList(ctx, types.ImageListOptions{})
	if err != nil {
		return nil, err
	}
	var out []domain.BuildImage
	for _, img := range list {
		for _, tag := range img.RepoTags {
			if strings.HasPrefix(tag, buildImagePrefix) {
				out = append(out, domain.BuildImage{Ref: tag, Created: time.Unix(img.Created, 0)})
			}
		}
	}
	return out, nil
}

// RemoveImage removes a build's image and the untagged layers only it used.
// An image a container still runs from is refused by Docker, and left.
func (e *DockerEngine) RemoveImage(ctx context.Context, ref string) error {
	_, err := e.cli.ImageRemove(ctx, ref, types.ImageRemoveOptions{PruneChildren: true})
	if err != nil && client.IsErrNotFound(err) {
		return nil
	}
	return err
}

// PruneLeftovers removes untagged images nothing uses and build cache
// unused for a week.
func (e *DockerEngine) PruneLeftovers(ctx context.Context) (uint64, error) {
	images, err := e.cli.ImagesPrune(ctx, filters.NewArgs(filters.Arg("dangling", "true")))
	if err != nil {
		return 0, err
	}
	cache, err := e.cli.BuildCachePrune(ctx, types.BuildCachePruneOptions{
		All: true, Filters: filters.NewArgs(filters.Arg("until", buildCacheKeptFor.String())),
	})
	if err != nil {
		return images.SpaceReclaimed, err
	}
	return images.SpaceReclaimed + cache.SpaceReclaimed, nil
}
