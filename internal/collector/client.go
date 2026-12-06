package collector

import (
	"context"

	"github.com/ceph/go-ceph/rgw/admin"
)

// RGWClient is the subset of the RGW Admin Ops client used by collectors.
// *rgw.Client satisfies this interface.
type RGWClient interface {
	ListBucketsWithStat(ctx context.Context) ([]admin.Bucket, error)
	GetUsers(ctx context.Context) (*[]string, error)
	GetUser(ctx context.Context, user admin.User) (admin.User, error)
	GetAccount(ctx context.Context, id string) (admin.Account, error)
}
