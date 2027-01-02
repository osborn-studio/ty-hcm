// 外置资料的封闭、删除和查证共用材料根下的企业文件锁，两个进程不会同时处理同一家企业。
package perstore

import (
	"context"
	"errors"
	"fmt"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/per"
)

// purgeFenceKey 上下文中记录本次持锁对象，只由 WithPurgeObject 写入。
type purgeFenceKey struct{}

// WithPurgeObject 持锁期间执行回调。进程退出时系统自动放锁，等锁遵守调用方的截止时间。
func WithPurgeObject(ctx context.Context, key per.PurgeKey, run func(context.Context) error) error {
	if key.Tenant <= 0 || key.ID <= 0 || key.UID == "" || run == nil {
		return errors.New("资料互斥参数无效")
	}
	root, err := materialRoot()
	if err != nil {
		return err
	}
	defer cleanup.Finish(root.Close)
	// 锁名不符合任何资料的键格式，不会被当成资料删除。
	f, err := openMaterialFence(root, fmt.Sprintf(".per-purge-%d.lock", key.Tenant))
	if err != nil {
		return err
	}
	defer cleanup.Finish(f.Close)
	if err = lockMaterialParts(ctx, f); err != nil {
		return err
	}
	return run(context.WithValue(ctx, purgeFenceKey{}, key))
}

// PurgeClosed 证明原来的删除请求已经终止。本机删除只在持锁期间同步执行，
// 现在由本方持有同一把锁，原请求就不可能还在进行。没有持锁时一律答否。
func PurgeClosed(ctx context.Context, order per.PurgeOrder) (bool, error) {
	held, ok := ctx.Value(purgeFenceKey{}).(per.PurgeKey)
	return ok && order.Action == per.PurgeCheck && held == order.Key && ctx.Err() == nil, nil
}
