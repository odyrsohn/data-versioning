package storage

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// s3API is the slice of the S3 client the deleter needs — an interface seam
// so tests can fake the SDK.
type s3API interface {
	ListObjectsV2(ctx context.Context, params *s3.ListObjectsV2Input, optFns ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
	DeleteObjects(ctx context.Context, params *s3.DeleteObjectsInput, optFns ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error)
}

// S3Deleter purges every object under a prefix in one S3 bucket — the
// production AWS tier backend (CLOUD/TIER_PROVIDER=s3). Current versions
// are hard-deleted here; noncurrent (soft-deleted) versions are wiped by
// the bucket lifecycle policy (iac/aws/s3.tf noncurrent_version_expiration),
// matching the saga's recoverable-window design.
type S3Deleter struct {
	client s3API
	bucket string
}

func NewS3Deleter(ctx context.Context, bucket string) (*S3Deleter, error) {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}
	return &S3Deleter{client: s3.NewFromConfig(cfg), bucket: bucket}, nil
}

func (d *S3Deleter) DeletePrefix(ctx context.Context, prefix string) (int, error) {
	deleted := 0
	var continuation *string

	for {
		page, err := d.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(d.bucket),
			Prefix:            aws.String(prefix),
			ContinuationToken: continuation,
		})
		if err != nil {
			return deleted, fmt.Errorf("list %s/%s: %w", d.bucket, prefix, err)
		}
		if len(page.Contents) == 0 {
			break // idempotent: an already-purged prefix is a no-op
		}

		objects := make([]types.ObjectIdentifier, 0, len(page.Contents))
		for _, obj := range page.Contents {
			objects = append(objects, types.ObjectIdentifier{Key: obj.Key})
		}
		out, err := d.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: aws.String(d.bucket),
			Delete: &types.Delete{Objects: objects, Quiet: aws.Bool(true)},
		})
		if err != nil {
			return deleted, fmt.Errorf("delete batch in %s/%s: %w", d.bucket, prefix, err)
		}
		if len(out.Errors) > 0 {
			first := out.Errors[0]
			return deleted, fmt.Errorf("delete failed for %s: %s", aws.ToString(first.Key), aws.ToString(first.Message))
		}
		deleted += len(objects)

		if page.IsTruncated == nil || !*page.IsTruncated {
			break
		}
		continuation = page.NextContinuationToken
	}
	return deleted, nil
}
