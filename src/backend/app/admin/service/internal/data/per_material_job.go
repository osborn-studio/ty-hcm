// 资料维护只接受真实保存期或调度方逐项核准的任务，绝不从任意企业行推定作业身份。
package data

import (
	"context"
	"fmt"
	"math"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/roles"
)

// MaterialJobs 调度方在企业锁前后按具体退钥版本或清理范围核任务、租约和处理资格。
// 正式调度未接入时保持为空，禁止外删、回填和退钥。
type MaterialJobs struct {
	Retire    func(context.Context, *ent.Tx, KeyEdition) (*ent.HcmExecution, error) // 独立的退钥任务。
	Sweep     func(context.Context, *ent.Tx, int64) (*ent.HcmExecution, error)      // 本企业临时分块清理任务。
	WithParts func(context.Context, int64, func(context.Context) error) error       // 覆盖同企业临时件的事务外删除互斥。
}

// RegisteredRetire 从登记的任务队列取本企业唯一的退钥指令，不自行构造任务。
func RegisteredRetire(ctx context.Context, tx *ent.Tx, k KeyEdition) (*ent.HcmExecution, error) {
	// 企业、用途和版本必须完整且为受控键，缺项不进入任务查询。
	if tx == nil || k.Tenant <= 0 || !itemCode.MatchString(k.Item) || k.Version <= 0 {
		return nil, errSecret
	}
	key := fmt.Sprintf("%s/%d", k.Item, k.Version)
	row, err := tx.HcmExecution.Query().Where(e.TenantID(k.Tenant), e.HandlerCodeHasPrefix("PER_"), e.EffectKey(key), e.State("READY")).
		Order(e.ByID()).First(ctx)
	if err != nil {
		return nil, errSecret
	}
	return row, nil
}

// firstUseJob 只在取锁前定位本件的持久用途。
func firstUseJob(ctx context.Context, tx *ent.Tx, tenant, secret int64) (*ent.HcmPerRetention, error) {
	return tx.HcmPerRetention.Query().Where(u.TenantID(tenant), u.SecretID(secret)).Order(u.ByID()).First(ctx)
}

// RegisteredSweep 从登记的任务队列取本企业唯一的临时分块清理指令。
// 正式调度未登记清理任务时返回拒绝，调用方不得自行构造指令。
func RegisteredSweep(ctx context.Context, tx *ent.Tx, tenant int64) (*ent.HcmExecution, error) {
	if tx == nil || tenant <= 0 || tenant > math.MaxUint32 {
		return nil, errSecret
	}
	row, err := tx.HcmExecution.Query().Where(e.TenantID(tenant), e.HandlerCode("PER_UPLOAD_SWEEP"), e.EffectKey("SWEEP"), e.State("READY")).Only(ctx)
	if err != nil {
		return nil, errSecret
	}
	// 由 lockScheduled 在企业锁前后复验。调度方传入的时刻不能提前启用预约作业。
	now, err := roles.CurrentTime(ctx, tx, uint32(tenant))
	if err != nil || now.Before(row.DueAt) || !approvedSweep(ctx, tx, row) {
		return nil, errSecret
	}
	return row, nil
}

// approvedSweep 只认同企业同账套原单的当前核准修订，不能沿用退回或已被替换的旧稿。
func approvedSweep(ctx context.Context, tx *ent.Tx, row *ent.HcmExecution) bool {
	rev, err := tx.HcmRevision.Query().Where(r.ID(row.RevisionID), r.TenantID(row.TenantID), r.BookID(row.BookID),
		r.ApprovalState("APPROVED")).Select(r.FieldCaseID, r.FieldRevisionNo).Only(ctx)
	if err != nil {
		return false
	}
	ok, err := tx.HcmCase.Query().Where(c.TenantID(row.TenantID), c.BookID(row.BookID), c.ID(rev.CaseID),
		c.BusinessCode("PER"), c.CurrentNo(rev.RevisionNo)).Exist(ctx)
	return err == nil && ok
}

// lockUseJob 按本件持久用途定位，独立清除与重封不代表原经办人办理。
func lockUseJob(ctx context.Context, tx *ent.Tx, tenant, secret int64) error {
	row, err := firstUseJob(ctx, tx, tenant, secret)
	if err != nil {
		return err
	}
	return lockKnownUse(ctx, tx, row)
}

// lockKnownUse 独立清除与重封不代表原经办人办理。
func lockKnownUse(ctx context.Context, tx *ent.Tx, row *ent.HcmPerRetention) error {
	if _, err := roles.LockPersonnelJob(ctx, tx, row, nil); err != nil {
		return err
	}
	// 取锁期间保存期若已改挂或换版，本轮放弃。
	ok, err := tx.HcmPerRetention.Query().Where(u.TenantID(row.TenantID), u.SecretID(row.SecretID), u.ID(row.ID), u.Version(row.Version)).Exist(ctx)
	if err != nil || !ok {
		return errSecret
	}
	return nil
}

// lockScheduled 调度方按核准事实取得实际指令。锁前后核对来源，状态和处理条件由同一调度方复核。
func lockScheduled[T any](ctx context.Context, tx *ent.Tx, tenant int64, source jobSource[T]) error {
	if source.resolve == nil {
		return errSecret
	}
	first, err := source.resolve(ctx, tx, source.key)
	if err != nil || first == nil || first.TenantID != tenant {
		return errSecret
	}
	if _, err = roles.LockPersonnelJob(ctx, tx, first, nil); err != nil {
		return err
	}
	// 同一目标在等待锁期间可能重新调度，只接受原任务及其原始版本。
	current, err := source.resolve(ctx, tx, source.key)
	if err != nil || current == nil || current.ID != first.ID || current.TenantID != tenant || current.Version != first.Version {
		return errSecret
	}
	return nil
}

// jobSource 每次只能传入该项维护自身的业务键。
type jobSource[T any] struct {
	key     T                                                            // 受控维护目标。
	resolve func(context.Context, *ent.Tx, T) (*ent.HcmExecution, error) // 从登记的任务队列查找。
}
