package service

import (
	"context"
	"fmt"
	"log"
	"sort"
	"time"

	"platform-api/internal/domain"
)

// Image retention: a build's images are kept only while they can still be
// wanted. Every build used to keep its images for good; on the LAN host on
// 2026-12-04 that was some 600 images (31.6 GB, 89% of the disk), most of
// them versions no one could still roll back to.
//
// Per application that isn't deleted, the images kept are those of:
//   - a build a deployment uses now (live, on its way, waiting for
//     approval, suspended);
//   - the last RetentionDeployedVersions builds that went live: the current
//     version and the ones before it, to roll back to;
//   - its newest build, which may be about to be deployed;
//   - any build finished within RetentionGrace.
//
// The rest are removed and the build marked, so a rollback to it is refused
// up front (Build.Deployable) instead of failing half way. Images no build
// owns any more (a deleted application's, a failed build's) are removed
// once older than RetentionGrace.
const (
	RetentionDeployedVersions = 4
	RetentionGrace            = 24 * time.Hour
)

// ImageRetentionRepository is the builds' side (postgres.BuildRepo).
type ImageRetentionRepository interface {
	ListForRetention(ctx context.Context) ([]domain.RetentionBuild, error)
	// KnownImageRefs is every image reference any build recorded.
	KnownImageRefs(ctx context.Context) (map[string]bool, error)
	MarkImagesRemoved(ctx context.Context, buildID string) error
}

// BuildImageStore is Docker's side (buildengine.DockerEngine).
type BuildImageStore interface {
	ListBuildImages(ctx context.Context) ([]domain.BuildImage, error)
	// RemoveImage removes one image; one already gone is no error.
	RemoveImage(ctx context.Context, ref string) error
	// PruneLeftovers removes untagged images and old build cache, and
	// returns the bytes freed.
	PruneLeftovers(ctx context.Context) (uint64, error)
}

type ImageRetentionService struct {
	builds ImageRetentionRepository
	images BuildImageStore
	now    func() time.Time
	// pruneHost: also prune the daemon's untagged images and old build
	// cache. On the platform's own host that is the platform's; on a
	// machine whose Docker other projects share, it would be theirs too.
	pruneHost bool
}

func NewImageRetentionService(builds ImageRetentionRepository, images BuildImageStore, pruneHost bool) *ImageRetentionService {
	return &ImageRetentionService{builds: builds, images: images, now: time.Now, pruneHost: pruneHost}
}

// Sweep applies the retention rules once. Returns how many images it
// removed.
func (s *ImageRetentionService) Sweep(ctx context.Context) (int, error) {
	candidates, err := s.builds.ListForRetention(ctx)
	if err != nil {
		return 0, err
	}
	keep := s.kept(candidates)
	removed := 0
	for _, b := range candidates {
		if keep[b.ID] {
			continue
		}
		all := true
		for _, ref := range b.ImageRefs {
			if err := s.images.RemoveImage(ctx, ref); err != nil {
				log.Printf("image retention: remove %s: %v", ref, err)
				all = false
				continue
			}
			removed++
		}
		if !all {
			continue // tried again next sweep; the build stays deployable meanwhile
		}
		if err := s.builds.MarkImagesRemoved(ctx, b.ID); err != nil {
			return removed, fmt.Errorf("mark build %s: %w", b.ID, err)
		}
	}

	known, err := s.builds.KnownImageRefs(ctx)
	if err != nil {
		return removed, err
	}
	images, err := s.images.ListBuildImages(ctx)
	if err != nil {
		return removed, err
	}
	for _, img := range images {
		if known[img.Ref] || s.now().Sub(img.Created) < RetentionGrace {
			continue
		}
		if err := s.images.RemoveImage(ctx, img.Ref); err != nil {
			log.Printf("image retention: remove %s (no build owns it): %v", img.Ref, err)
			continue
		}
		removed++
	}

	if !s.pruneHost {
		return removed, nil
	}
	// Untagged images pile up on their own: every base image a build pulls
	// anew leaves the one it replaced untagged. 24.5 GB of them on the LAN
	// host on 2026-12-04.
	if freed, err := s.images.PruneLeftovers(ctx); err != nil {
		log.Printf("image retention: prune: %v", err)
	} else if freed > 0 {
		log.Printf("image retention: freed %d MB of untagged images and old build cache", freed>>20)
	}
	return removed, nil
}

// kept is the builds whose images stay.
func (s *ImageRetentionService) kept(builds []domain.RetentionBuild) map[string]bool {
	keep := map[string]bool{}
	byApp := map[string][]domain.RetentionBuild{}
	for _, b := range builds {
		if b.ApplicationDeleted {
			continue // nothing of a deleted application is kept
		}
		byApp[b.ApplicationID] = append(byApp[b.ApplicationID], b)
		if b.InUse || s.now().Sub(b.CompletedAt) < RetentionGrace {
			keep[b.ID] = true
		}
	}
	for _, list := range byApp {
		newest := list[0]
		var deployed []domain.RetentionBuild
		for _, b := range list {
			if b.CompletedAt.After(newest.CompletedAt) {
				newest = b
			}
			if b.LastDeployedAt != nil {
				deployed = append(deployed, b)
			}
		}
		keep[newest.ID] = true
		sort.Slice(deployed, func(i, j int) bool { return deployed[i].LastDeployedAt.After(*deployed[j].LastDeployedAt) })
		for i := 0; i < len(deployed) && i < RetentionDeployedVersions; i++ {
			keep[deployed[i].ID] = true
		}
	}
	return keep
}
