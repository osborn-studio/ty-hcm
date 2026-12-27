// 人员锁由数据库持有。此处只记成功取锁的事务和身份，不缓存权限或资料。
package roles

import (
	"context"
	"slices"
	"sync"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// personnelOwner 只保留本事务完成锁前后核对的主体，后台批次仍须另核原申请人。
type personnelOwner struct {
	tenant, user, member uint32   // 人员请求的企业、账号与成员。
	book, epoch          int64    // 选账和账号代次。
	batch                int64    // 后台实际核验的文件批次。
	related              []uint32 // 批次取锁时已核对的相关账号。
}

// personnelOwners 以实际事务指针隔离本机并发操作，不接受客户端声明已持锁。
var personnelOwners sync.Map

// rememberPersonnel 只在统一锁全部取得且查键稳定后登记，事务取消或结束立即移除。
func rememberPersonnel(ctx context.Context, tx *ent.Tx, owner personnelOwner) {
	personnelOwners.Store(tx, owner)
	stop := context.AfterFunc(ctx, func() { personnelOwners.Delete(tx) })
	// 在执行后续提交或回滚钩子之前关闭读取，失败重试必须重新开事务取锁。
	release := func() {
		stop()
		personnelOwners.Delete(tx)
	}
	tx.OnCommit(func(next ent.Committer) ent.Committer {
		release()
		return next
	})
	tx.OnRollback(func(next ent.Rollbacker) ent.Rollbacker {
		release()
		return next
	})
}

// HoldsPersonnel 只确认当前事务为本人或包含本人账号的原批取过统一锁，不代替授权判断。
func HoldsPersonnel(tx *ent.Tx, actor Actor, batch int64) bool {
	raw, ok := personnelOwners.Load(tx)
	if !ok || actor.UserID == 0 || actor.BookID <= 0 || batch <= 0 {
		return false
	}
	owner := raw.(personnelOwner)
	if owner.tenant != actor.TenantID {
		return false
	}
	// 批次任务的账套及原申请人由读取方根据同一批次行独立复核。
	if owner.batch != 0 {
		return owner.batch == batch && slices.Contains(owner.related, actor.UserID)
	}
	return owner.user == actor.UserID && owner.book == actor.BookID && owner.member == actor.MembershipID && owner.epoch == actor.Epoch
}
