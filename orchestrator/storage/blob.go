package storage

import (
	"context"
	"fmt"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
)

// blobAPI is the slice of the azblob client the deleter needs — an
// interface seam so tests can fake the SDK (paging is flattened into a
// list-names call to keep the fake trivial).
type blobAPI interface {
	ListBlobNames(ctx context.Context, container, prefix string) ([]string, error)
	DeleteBlob(ctx context.Context, container, name string) error
}

// azblobClient adapts *azblob.Client to blobAPI.
type azblobClient struct {
	client *azblob.Client
}

func (a *azblobClient) ListBlobNames(ctx context.Context, container, prefix string) ([]string, error) {
	var names []string
	pager := a.client.NewListBlobsFlatPager(container, &azblob.ListBlobsFlatOptions{Prefix: &prefix})
	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Segment.BlobItems {
			if item.Name != nil {
				names = append(names, *item.Name)
			}
		}
	}
	return names, nil
}

func (a *azblobClient) DeleteBlob(ctx context.Context, container, name string) error {
	_, err := a.client.DeleteBlob(ctx, container, name, nil)
	return err
}

// BlobDeleter purges every blob under a prefix in one Azure Blob container —
// the Azure tier backend (TIER_PROVIDER=azure; ≙ S3Deleter). Soft-deleted
// versions are wiped by the storage lifecycle policy
// (iac/azure/storage.tf version delete-after-days), same recoverable-window
// design as AWS. Auth is DefaultAzureCredential (managed identity in
// Container Apps, `az login` locally).
type BlobDeleter struct {
	client    blobAPI
	container string
}

func NewBlobDeleter(accountURL, container string) (*BlobDeleter, error) {
	cred, err := azidentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return nil, fmt.Errorf("azure credential: %w", err)
	}
	client, err := azblob.NewClient(accountURL, cred, nil)
	if err != nil {
		return nil, fmt.Errorf("blob client: %w", err)
	}
	return &BlobDeleter{client: &azblobClient{client: client}, container: container}, nil
}

func (d *BlobDeleter) DeletePrefix(ctx context.Context, prefix string) (int, error) {
	names, err := d.client.ListBlobNames(ctx, d.container, prefix)
	if err != nil {
		return 0, fmt.Errorf("list %s/%s: %w", d.container, prefix, err)
	}
	deleted := 0
	for _, name := range names {
		if err := d.client.DeleteBlob(ctx, d.container, name); err != nil {
			return deleted, fmt.Errorf("delete %s/%s: %w", d.container, name, err)
		}
		deleted++
	}
	return deleted, nil // idempotent: empty prefix deletes nothing, no error
}
