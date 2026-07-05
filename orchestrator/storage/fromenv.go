package storage

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/odyrsohn/mlops/data-versioning/orchestrator/saga"
)

// TierNames is the fixed saga step order: data stores first, metadata LAST
// (metadata is the evidence the other purges happened).
var TierNames = []string{"hot", "cold", "archive", "metadata"}

// TiersFromEnv builds the saga's purge steps for the configured provider —
// the app-layer half of the multi-cloud contract (docs/cloud-portability.md):
//
//	TIER_PROVIDER=dir    (default) local directories under TIER_ROOT — dev mode
//	TIER_PROVIDER=s3     one bucket per tier: TIER_BUCKET_HOT|COLD|ARCHIVE|METADATA
//	TIER_PROVIDER=azure  one container per tier (named after the tier) in the
//	                     storage account at TIER_ACCOUNT_URL
//
// Switching clouds is configuration, never a code change.
func TiersFromEnv(ctx context.Context) ([]saga.Step, error) {
	provider := os.Getenv("TIER_PROVIDER")
	if provider == "" {
		provider = "dir"
	}

	steps := make([]saga.Step, 0, len(TierNames))
	switch provider {
	case "dir":
		root := os.Getenv("TIER_ROOT")
		if root == "" {
			root = "/var/lib/wipeout/tiers"
		}
		for _, name := range TierNames {
			steps = append(steps, &PrefixTier{TierName: name, Deleter: &DirDeleter{Root: root + "/" + name}})
		}

	case "s3":
		for _, name := range TierNames {
			envKey := "TIER_BUCKET_" + strings.ToUpper(name)
			bucket := os.Getenv(envKey)
			if bucket == "" {
				return nil, fmt.Errorf("TIER_PROVIDER=s3 requires %s", envKey)
			}
			deleter, err := NewS3Deleter(ctx, bucket)
			if err != nil {
				return nil, err
			}
			steps = append(steps, &PrefixTier{TierName: name, Deleter: deleter})
		}

	case "azure":
		accountURL := os.Getenv("TIER_ACCOUNT_URL")
		if accountURL == "" {
			return nil, fmt.Errorf("TIER_PROVIDER=azure requires TIER_ACCOUNT_URL")
		}
		for _, name := range TierNames {
			deleter, err := NewBlobDeleter(accountURL, name)
			if err != nil {
				return nil, err
			}
			steps = append(steps, &PrefixTier{TierName: name, Deleter: deleter})
		}

	default:
		return nil, fmt.Errorf("unknown TIER_PROVIDER %q (want dir, s3 or azure)", provider)
	}
	return steps, nil
}
