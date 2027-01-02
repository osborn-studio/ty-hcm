// 取消时持久化到期回查指令。后台只按数据库中的任务和入口重新发现账号。
package data

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/roles"
)

// expiryDigest 绑定取消时的唯一入口和账号，不把本人资料放进任务。
// 任务写入后不能改。入口跟随账号升代时版本和代次同加一，差值不变，其他改动都会对不上。
func expiryDigest(r *ent.HcmPerEntryAccess) string {
	raw := fmt.Sprintf("%d/%d/%d/%d/%d", r.TenantID, r.BookID, r.ID, r.UserID, r.Version-r.Epoch)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
}

// schedule 由原取消命令在已锁事务内调用，任务写入失败时入口一并回滚。
func (k EntryExpiry) schedule(ctx context.Context, tx *ent.Tx, r *ent.HcmPerEntryAccess) error {
	ref := strconv.FormatInt(r.ID, 10)
	return tx.HcmPerDelivery.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetCommandID(k.Command).
		SetKind("ENTRY_EXPIRY").SetInstructionKey("expire-entry:" + ref).SetTargetRef(ref).SetPayloadDigest(expiryDigest(r)).
		SetState("PENDING").SetNextAt(*r.ExpiresAt).Exec(ctx)
}

// expiryJob 调度仅提供任务键与版本，入口、企业和到期时刻均从主库复核。
type expiryJob struct {
	task    *ent.HcmPerDelivery    // 调度时选取的持久任务
	at      time.Time              // 本轮服务时刻
	entry   *ent.HcmPerEntryAccess // 企业锁内重读的原入口
	command int64                  // 不可改写的取消命令
}

// related 禁止借用通知或其他投递。未到期、已处理或被其他执行持租约的任务不领取。
func (j *expiryJob) related(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
	row, err := tx.HcmPerDelivery.Query().Where(d.ID(j.task.ID), d.TenantID(j.task.TenantID), d.Version(j.task.Version),
		d.Kind("ENTRY_EXPIRY"), d.State("PENDING"), d.NextAtLTE(j.at), d.Or(d.LeaseUntilIsNil(), d.LeaseUntilLTE(j.at))).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, roles.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	return j.expiringAccount(ctx, tx, row)
}

// expiringAccount 由取消指令锁定同代专号，防止复用过期任务。
func (j *expiryJob) expiringAccount(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDelivery) ([]uint32, error) {
	id, err := strconv.ParseInt(row.TargetRef, 10, 64)
	if err != nil {
		return nil, roles.ErrConflict
	}
	r, err := tx.HcmPerEntryAccess.Query().Where(e.TenantID(row.TenantID), e.BookID(row.BookID), e.ID(id), e.State("CANCELLED")).Only(ctx)
	if err != nil {
		return nil, err
	}
	// 身份变更或入口被单独改过，不能复用旧任务。代次是否仍与账号一致由回收时在锁内核对。
	if r.UserID <= 0 || r.UserID > math.MaxUint32 || row.PayloadDigest != expiryDigest(r) {
		return nil, roles.ErrConflict
	}
	j.entry, j.command = r, row.CommandID
	return []uint32{uint32(r.UserID)}, nil
}

// RunEntryExpiry 同事务取后台锁、重算全部工作、收本单并确认任务，不向请求开放。
func RunEntryExpiry(ctx context.Context, tx *ent.Tx, task *ent.HcmPerDelivery, at time.Time) error {
	if tx == nil || at.IsZero() {
		return roles.ErrInvalid
	}
	j := expiryJob{task: task, at: at}
	if _, err := roles.LockPersonnelJob(ctx, tx, task, j.related); err != nil {
		return err
	}
	r := j.entry
	k := EntryExpiry{Tenant: uint32(r.TenantID), User: uint32(r.UserID), Epoch: r.Epoch, Access: r.ID, Version: r.Version, Command: j.command, At: at}
	if err := ExpireEntry(ctx, tx, k); err != nil {
		return err
	}
	return tx.HcmPerDelivery.UpdateOneID(task.ID).Where(d.Version(task.Version), d.State("PENDING")).
		SetState("CONFIRMED").AddAttempt(1).AddVersion(1).Exec(ctx)
}

// employed 从当前唯一有效绑定定位人员。待激活无绑定的入口不得在换绑后停用新主体。
func (j expiryJob) employed(ctx context.Context, tx *ent.Tx) (bool, error) {
	r := j.entry
	rows, err := tx.HcmPersonBinding.Query().Where(b.UserID(r.UserID), b.EndedAtIsNil()).Order(ent.Asc(b.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return false, err
	}
	if r.BindingID == nil && len(rows) == 0 {
		return false, nil
	}
	if len(rows) != 1 || r.BindingID == nil || rows[0].ID != *r.BindingID {
		return false, roles.ErrConflict
	}
	return (entryEmployment{tenant: r.TenantID, key: rows[0].PersonKey, at: j.at}).employed(ctx, tx)
}

// entryEmployment 账号到期和本人复核使用同一工作集合。
type entryEmployment struct {
	tenant int64     // 真实企业
	key    string    // 已核定人员键
	at     time.Time // 办理时刻
}

// employed 归并后仍需包含直接别名下的全部工作。
func (v entryEmployment) employed(ctx context.Context, tx *ent.Tx) (bool, error) {
	person, err := tx.HcmPerPerson.Query().Where(p.TenantID(v.tenant), p.PersonKey(v.key)).Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// 旧档归并后按当前根的所有公司和账套核验。
	root := person.ID
	if person.CanonicalID != nil {
		root = *person.CanonicalID
	}
	uses, err := LockProfileWorks(ctx, tx, ProfileWorkQuery{Tenant: v.tenant, Person: root, At: v.at})
	return len(uses) > 0, err
}
