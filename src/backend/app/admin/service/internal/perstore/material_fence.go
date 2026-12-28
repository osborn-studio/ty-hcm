// 分块清理、合件、退钥共同持有材料根下的企业文件锁，覆盖相邻数据库事务之外的删除时间。
package perstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// WithMaterialParts 锁文件不随临时件清除，两个进程重开同一路径时仍锁同一文件。
func WithMaterialParts(ctx context.Context, tenant int64, run func(context.Context) error) error {
	if tenant <= 0 || run == nil {
		return errors.New("分块互斥参数无效")
	}
	root, err := materialRoot()
	if err != nil {
		return err
	}
	defer cleanup.Finish(root.Close)
	// 专属锁名不符合任何临时件或原件的键格式。
	name := fmt.Sprintf(".per-parts-%d.lock", tenant)
	f, err := openMaterialFence(root, name)
	if err != nil {
		return err
	}
	defer cleanup.Finish(f.Close)
	if err = lockMaterialParts(ctx, f); err != nil {
		return err
	}
	return run(ctx)
}

// lockMaterialParts 等锁遵守请求截止，回调完成或进程退出时文件关闭才释放。
func lockMaterialParts(ctx context.Context, f *os.File) error {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for ctx.Err() == nil {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return ctx.Err()
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return err
		}
		// 其他企业各用自己的锁，等待中不占用业务连接。
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
	return ctx.Err()
}

// openMaterialFence 两个调度方同时首次建锁时，竞争方只重开胜者已建的文件，不替换锁。
func openMaterialFence(root *os.Root, name string) (*os.File, error) {
	const flags = os.O_RDWR | syscall.O_NOFOLLOW
	file, err := root.OpenFile(name, flags|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) || errors.Is(err, os.ErrNotExist) {
		// 同名创建竞争可能返回 ENOENT，重开仍失败就停止，不得无锁继续。
		return root.OpenFile(name, flags, 0)
	}
	return file, err
}
