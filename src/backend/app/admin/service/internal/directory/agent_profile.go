// 入职专用账号能不能使用个人令牌，只看今天有没有在职工作。
package directory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
)

// HasActiveJob 在调用方已核过身份的快照里判断，与「我的资料」用同一次装配。
func HasActiveJob(ctx context.Context, db *ent.Client, k identity.ProfileScope) (bool, error) {
	out, err := newProfileLoad(ctx, db, k).load()
	return len(out.Jobs) > 0, err
}
