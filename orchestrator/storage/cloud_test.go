package storage

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// --- S3Deleter with a fake s3API --------------------------------------------

type fakeS3 struct {
	objects map[string]struct{}
	fail    bool
}

func (f *fakeS3) ListObjectsV2(_ context.Context, params *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	if f.fail {
		return nil, context.DeadlineExceeded
	}
	var contents []types.Object
	for key := range f.objects {
		if strings.HasPrefix(key, aws.ToString(params.Prefix)) {
			contents = append(contents, types.Object{Key: aws.String(key)})
		}
	}
	return &s3.ListObjectsV2Output{Contents: contents, IsTruncated: aws.Bool(false)}, nil
}

func (f *fakeS3) DeleteObjects(_ context.Context, params *s3.DeleteObjectsInput, _ ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	for _, obj := range params.Delete.Objects {
		delete(f.objects, aws.ToString(obj.Key))
	}
	return &s3.DeleteObjectsOutput{}, nil
}

func TestS3DeleterPurgesOnlyThePrefix(t *testing.T) {
	fake := &fakeS3{objects: map[string]struct{}{
		"tenants/acme/a.json":  {},
		"tenants/acme/b.json":  {},
		"tenants/other/c.json": {},
	}}
	d := &S3Deleter{client: fake, bucket: "hot"}

	n, err := d.DeletePrefix(context.Background(), "tenants/acme/")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("want 2 deleted, got %d", n)
	}
	if _, kept := fake.objects["tenants/other/c.json"]; !kept {
		t.Fatal("purge must not touch other tenants")
	}
}

func TestS3DeleterIdempotentOnEmptyPrefix(t *testing.T) {
	d := &S3Deleter{client: &fakeS3{objects: map[string]struct{}{}}, bucket: "hot"}
	n, err := d.DeletePrefix(context.Background(), "tenants/gone/")
	if err != nil || n != 0 {
		t.Fatalf("empty prefix must be a no-op: n=%d err=%v", n, err)
	}
}

func TestS3DeleterPropagatesErrors(t *testing.T) {
	d := &S3Deleter{client: &fakeS3{fail: true}, bucket: "hot"}
	if _, err := d.DeletePrefix(context.Background(), "tenants/acme/"); err == nil {
		t.Fatal("expected transient error to propagate (saga retries it)")
	}
}

// --- BlobDeleter with a fake blobAPI ----------------------------------------

type fakeBlob struct {
	blobs map[string]struct{} // "container/name"
	fail  bool
}

func (f *fakeBlob) ListBlobNames(_ context.Context, container, prefix string) ([]string, error) {
	if f.fail {
		return nil, context.DeadlineExceeded
	}
	var names []string
	for key := range f.blobs {
		c, name, _ := strings.Cut(key, "/")
		if c == container && strings.HasPrefix(name, prefix) {
			names = append(names, name)
		}
	}
	return names, nil
}

func (f *fakeBlob) DeleteBlob(_ context.Context, container, name string) error {
	delete(f.blobs, container+"/"+name)
	return nil
}

func TestBlobDeleterPurgesOnlyThePrefix(t *testing.T) {
	fake := &fakeBlob{blobs: map[string]struct{}{
		"hot/tenants/acme/a.json":  {},
		"hot/tenants/other/b.json": {},
		"cold/tenants/acme/c.json": {},
	}}
	d := &BlobDeleter{client: fake, container: "hot"}

	n, err := d.DeletePrefix(context.Background(), "tenants/acme/")
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("want 1 deleted, got %d", n)
	}
	if _, kept := fake.blobs["hot/tenants/other/b.json"]; !kept {
		t.Fatal("purge must not touch other tenants")
	}
	if _, kept := fake.blobs["cold/tenants/acme/c.json"]; !kept {
		t.Fatal("purge must not touch other containers (tiers)")
	}
}

func TestBlobDeleterIdempotentOnEmptyPrefix(t *testing.T) {
	d := &BlobDeleter{client: &fakeBlob{blobs: map[string]struct{}{}}, container: "hot"}
	n, err := d.DeletePrefix(context.Background(), "tenants/gone/")
	if err != nil || n != 0 {
		t.Fatalf("empty prefix must be a no-op: n=%d err=%v", n, err)
	}
}

func TestBlobDeleterPropagatesErrors(t *testing.T) {
	d := &BlobDeleter{client: &fakeBlob{fail: true}, container: "hot"}
	if _, err := d.DeletePrefix(context.Background(), "tenants/acme/"); err == nil {
		t.Fatal("expected transient error to propagate (saga retries it)")
	}
}

// --- TiersFromEnv selection ---------------------------------------------------

func clearTierEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"TIER_PROVIDER", "TIER_ROOT", "TIER_ACCOUNT_URL",
		"TIER_BUCKET_HOT", "TIER_BUCKET_COLD", "TIER_BUCKET_ARCHIVE", "TIER_BUCKET_METADATA"} {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}
}

func TestTiersFromEnvDefaultsToDir(t *testing.T) {
	clearTierEnv(t)
	t.Setenv("TIER_ROOT", t.TempDir())

	steps, err := TiersFromEnv(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 4 {
		t.Fatalf("want 4 tiers, got %d", len(steps))
	}
	// Fixed saga order: metadata must be LAST.
	if steps[3].Name() != "metadata" {
		t.Fatalf("metadata must be the final step, got %s", steps[3].Name())
	}
	if _, ok := steps[0].(*PrefixTier).Deleter.(*DirDeleter); !ok {
		t.Fatalf("default must be DirDeleter, got %T", steps[0].(*PrefixTier).Deleter)
	}
}

func TestTiersFromEnvS3RequiresAllBuckets(t *testing.T) {
	clearTierEnv(t)
	t.Setenv("TIER_PROVIDER", "s3")
	t.Setenv("TIER_BUCKET_HOT", "hot-bucket") // cold/archive/metadata missing

	if _, err := TiersFromEnv(context.Background()); err == nil {
		t.Fatal("missing tier buckets must fail fast")
	}
}

func TestTiersFromEnvAzureRequiresAccountURL(t *testing.T) {
	clearTierEnv(t)
	t.Setenv("TIER_PROVIDER", "azure")

	if _, err := TiersFromEnv(context.Background()); err == nil {
		t.Fatal("TIER_PROVIDER=azure without TIER_ACCOUNT_URL must fail")
	}
}

func TestTiersFromEnvUnknownProviderRejected(t *testing.T) {
	clearTierEnv(t)
	t.Setenv("TIER_PROVIDER", "gcp")

	if _, err := TiersFromEnv(context.Background()); err == nil {
		t.Fatal("unknown provider must be rejected, not silently defaulted")
	}
}
