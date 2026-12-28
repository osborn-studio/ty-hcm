// 混件封闭事件的后台消费者。指令只指向经办部门的有权负责人，不复制原文或新增查看授权。
package data

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	batch "go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	doc "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	o "go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/per"
)

// MixedSource 必须由原批或原单回查，禁止直接传入任意接收账号。
type MixedSource struct {
	Tenant, Book         int64     // 原办理企业和账套
	Command, Case, Batch int64     // 原命令、原单或原批
	Leader               uint32    // 第二次复核时提供当前部门负责人账号
	At                   time.Time // 锁内派单时刻，资格与成员有效期均按此时核对
}

// MixedJob 由后台调度，部门解析方须先核原经办部门，并在拿到负责人后复核当前 HR 办理资格。
type MixedJob struct {
	Repo       PurgeRepo                                                   // 沿用同一会话、企业锁和范围守卫
	department func(context.Context, *ent.Tx, MixedSource) (uint32, error) // 原部门和接办权限
	now        func() time.Time                                            // 隔离测试的时点
}

// At 指定调度方的判定时点，未设置时使用服务端当前时刻。
func (j MixedJob) At(now func() time.Time) MixedJob {
	j.now = now
	return j
}

// Run 首次消费 MIXED 事件时执行，之后每天按企业清单重入。失败保持封闭待重试。
func (j MixedJob) Run(ctx context.Context, ref SecretRef) error {
	_, err := j.Enqueue(ctx, ref)
	return err
}

// Enqueue 只有实际写入新接办或提醒后才返回一。
func (j MixedJob) Enqueue(ctx context.Context, ref SecretRef) (int, error) {
	if j.department == nil {
		j.department = MixedDepartment
	}
	if ref.Version <= 0 {
		return 0, errSecret
	}
	k := per.PurgeKey{Tenant: ref.Tenant, ID: ref.ID, UID: ref.UID, Item: ref.Item}
	if j.Repo.WithLock == nil {
		return j.dispatch(ctx, k, ref.Version)
	}
	// 外置件必须实际进入同会话锁回调。
	count, result := 0, errSecret
	err := j.Repo.WithLock(ctx, k, func(c context.Context) error {
		count, result = j.dispatch(c, k, ref.Version)
		return result
	})
	if err != nil || result != nil {
		return 0, errSecret
	}
	return count, nil
}

// dispatch 复用 locked 内的 lockUseJob 和 roles.LockPersonnelJob，锁内重核版本与整件封闭。
func (j MixedJob) dispatch(ctx context.Context, k per.PurgeKey, version int64) (int, error) {
	p, err := j.Repo.locked(ctx, k)
	if err != nil {
		return 0, err
	}
	defer cleanup.Finish(p.Rollback)
	if p.row.Version != version || p.row.ObjectKey != nil && j.Repo.WithLock == nil {
		return 0, errSecret
	}
	// 到期清单中的未处理份额须先由封闭流程撤用。
	plan, err := p.inspect(ctx)
	if err == nil && p.scope.Mixed && p.scope.Preserved {
		return 0, nil
	}
	if err != nil || !plan.mixed || len(plan.revoke) > 0 || p.row.EraseState != "OPEN" {
		return 0, errSecret
	}
	return j.schedule(ctx, p)
}

// schedule 取本次原始归属后按当地日期决定派单。
func (j MixedJob) schedule(ctx context.Context, p *purgeTxn) (int, error) {
	source, err := p.mixedSource(ctx)
	if err != nil {
		return 0, err
	}
	// 等待业务锁及复核后才确定接办时点。
	source.At = j.dispatchAt()
	return j.enqueue(ctx, p, source)
}

// mixedSource 受理批次优先用批次的办理账套，不借任意一位员工的日期。
func (p *purgeTxn) mixedSource(ctx context.Context) (MixedSource, error) {
	src := MixedSource{Tenant: p.key.Tenant}
	row, err := p.HcmPerSecret.Query().Where(s.TenantID(src.Tenant), s.ID(p.key.ID)).
		Select(s.FieldCommandID, s.FieldBatchID, s.FieldCaseID).Only(ctx)
	if err != nil || row.CommandID == nil {
		return src, errSecret
	}
	src.Command = *row.CommandID
	// 只按原批的同命令确认来源。
	if row.BatchID != nil {
		src.Batch = *row.BatchID
		origin, e := p.HcmPerBatch.Query().Where(batch.TenantID(src.Tenant), batch.ID(src.Batch), batch.CommandID(src.Command)).Select(batch.FieldBookID).Only(ctx)
		if e != nil {
			return src, errSecret
		}
		src.Book = origin.BookID
		return src, nil
	}
	return p.mixedCase(ctx, src, row.CaseID)
}

// mixedCase 单据型多人证明必须存在同账套的原始用途。
func (p *purgeTxn) mixedCase(ctx context.Context, src MixedSource, id *int64) (MixedSource, error) {
	if id == nil {
		return src, errSecret
	}
	src.Case = *id
	origin, err := p.HcmPerDocket.Query().Where(doc.TenantID(src.Tenant), doc.CaseID(src.Case)).Select(doc.FieldBookID).Only(ctx)
	if err != nil {
		return src, errSecret
	}
	src.Book = origin.BookID
	exists, err := p.HcmPerRetention.Query().Where(u.TenantID(src.Tenant), u.SecretID(p.key.ID), u.BookID(src.Book), u.CaseID(src.Case)).Exist(ctx)
	if err != nil || !exists {
		return src, errSecret
	}
	return src, nil
}

// dispatchAt 只在实际派单临界段读取服务端时间。
func (j MixedJob) dispatchAt() time.Time {
	if j.now != nil {
		return j.now()
	}
	return time.Now().UTC()
}

// recipient 接办前重新取当前负责人，未核资格不可降级到该部门任意成员。
func (j MixedJob) recipient(ctx context.Context, tx *ent.Tx, src *MixedSource) (string, error) {
	org, err := j.department(ctx, tx, *src)
	if err != nil || org == 0 {
		return "", errSecret
	}
	unit, err := tx.OrgUnit.Query().Where(o.TenantID(uint32(src.Tenant)), o.ID(org), o.StatusEQ(o.StatusOn), o.DeletedAtIsNil()).
		Select(o.FieldLeaderID).Only(ctx)
	if err != nil || unit.LeaderID == nil || *unit.LeaderID == 0 {
		return "", errSecret
	}
	// 验证原部门没变且该人具有当前 HR 接办资格。
	src.Leader = *unit.LeaderID
	src.At = j.dispatchAt()
	current, err := j.department(ctx, tx, *src)
	if err != nil || org != current {
		return "", errSecret
	}
	return fmt.Sprintf("HR/%d/%d", org, src.Leader), nil
}

// enqueue 接办和提醒复用投递表唯一业务键，办理日按原账套时区。
func (j MixedJob) enqueue(ctx context.Context, p *purgeTxn, src MixedSource) (int, error) {
	book, err := p.HcmBook.Query().Where(b.TenantID(src.Tenant), b.ID(src.Book)).Only(ctx)
	if err != nil {
		return 0, errSecret
	}
	recipient, err := j.recipient(ctx, p.Tx, &src)
	if err != nil {
		return 0, err
	}
	// 提醒业务日必须与最后一次资格核定一致。
	p.now = src.At
	day, err := orgclock.Day(p.now, book.TimeZone)
	if err != nil {
		return 0, errSecret
	}
	return p.dailyMixed(ctx, src, day, recipient)
}

// dailyMixed 企业锁内按同一原件、版次和业务日核实投递历史。
func (p *purgeTxn) dailyMixed(ctx context.Context, src MixedSource, day, recipient string) (int, error) {
	prefix := fmt.Sprintf("MIXED.%d.%d.", p.key.ID, p.row.Version)
	previous, err := p.HcmPerDelivery.Query().Where(d.TenantID(src.Tenant), d.BookID(src.Book), d.KindIn("MIXED_ASSIGN", "MIXED_REMIND"),
		d.InstructionKeyHasPrefix(prefix)).Order(ent.Desc(d.FieldInstructionKey)).First(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return 0, errSecretFault
	}
	if previous != nil && previous.InstructionKey >= prefix+day {
		return 0, nil
	}
	if err = p.queueMixed(ctx, src, mixedNotice{prefix + day, recipient, previous == nil}); err != nil {
		return 0, err
	}
	return 1, nil
}

// mixedNotice 每件每天最多一条，无个人资料。
type mixedNotice struct {
	key, target string // 防重键和接办目的地
	first       bool   // 当日首次接办
}

// queueMixed 只写待投递意图，外部送达由原投递通道核实。
func (p *purgeTxn) queueMixed(ctx context.Context, src MixedSource, n mixedNotice) error {
	kind := "MIXED_REMIND"
	if n.first {
		kind = "MIXED_ASSIGN"
	}
	digest := sumText([]byte(n.key + "/" + n.target))
	err := p.HcmPerDelivery.Create().SetTenantID(src.Tenant).SetBookID(src.Book).SetCommandID(src.Command).
		SetInstructionKey(n.key).SetTargetRef(n.target).SetKind(kind).SetPayloadDigest(digest).SetState("PENDING").SetNextAt(p.now).Exec(ctx)
	if err != nil || p.Commit() != nil {
		return errSecretFault
	}
	return nil
}
