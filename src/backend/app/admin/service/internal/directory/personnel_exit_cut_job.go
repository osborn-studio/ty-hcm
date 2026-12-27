// 离职截止后台处理器按正式投递意图原子收权，不依赖定时任务的旧日期。
package directory

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperaccesslink"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	pb "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// RunExitCut 执行一条已到期的正式离职停权意图，调用方负责提交事务。
func RunExitCut(ctx context.Context, tx *ent.Tx, task *ent.HcmPerDelivery, at time.Time) error {
	if tx == nil || task == nil || at.IsZero() || viewer.FromContext(ctx) == nil {
		return roles.ErrInvalid
	}
	job := &exitCutJob{task: task, at: at}
	if _, err := roles.LockPersonnelJob(ctx, tx, task, job.related); err != nil {
		return err
	}
	return job.apply(ctx, tx)
}

// exitCutJob 保存锁前任务和锁内重读结果。
type exitCutJob struct {
	task *ent.HcmPerDelivery
	at   time.Time
	cut  *ent.HcmPerExitCurrent
	job  *ent.HcmPerEmployment
	users []uint32
}

// related 只按本次离职雇佣找当前账号，锁序由统一后台锁完成。
func (j *exitCutJob) related(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
	task, err := tx.HcmPerDelivery.Query().Where(d.ID(j.task.ID), d.TenantID(j.task.TenantID), d.BookID(j.task.BookID), d.Kind("EXIT_CUT"), d.State("PENDING"), d.NextAtLTE(j.at), d.Or(d.LeaseUntilIsNil(), d.LeaseUntilLTE(j.at))).Only(ctx)
	if err != nil { return nil, err }
	cut, err := tx.HcmPerExitCurrent.Query().Where(l.TenantID(task.TenantID), l.BookID(task.BookID), l.CutKey(task.InstructionKey), l.State("PENDING"), l.ClosedAtIsNil(), l.CutAtIsNil()).Only(ctx)
	if err != nil { return nil, err }
	job, err := tx.HcmPerEmployment.Query().Where(e.TenantID(cut.TenantID), e.ID(cut.EmploymentID)).Only(ctx)
	if err != nil { return nil, err }
	person, err := tx.HcmPerPerson.Query().Where(p.TenantID(job.TenantID), p.ID(job.PersonID)).Only(ctx)
	if err != nil { return nil, err }
	bindings, err := tx.HcmPersonBinding.Query().Where(pb.PersonKey(person.PersonKey), pb.EndedAtIsNil()).All(ctx)
	if err != nil { return nil, err }
	users := make([]uint32, 0, len(bindings))
	for _, row := range bindings { if row.UserID != nil { users = append(users, *row.UserID) } }
	j.cut, j.job, j.users = cut, job, users
	return users, nil
}

// apply 锁内重查截止、来源和任务，确保重放及改期旧意图均无副作用。
func (j *exitCutJob) apply(ctx context.Context, tx *ent.Tx) error {
	task, err := tx.HcmPerDelivery.Query().Where(d.ID(j.task.ID), d.Version(j.task.Version), d.State("PENDING"), d.Kind("EXIT_CUT"), d.NextAtLTE(j.at)).Only(ctx)
	if err != nil { return err }
	cut, err := tx.HcmPerExitCurrent.Query().Where(l.TenantID(task.TenantID), l.BookID(task.BookID), l.CutKey(task.InstructionKey), l.RevisionID(valueOf(task.RevisionID)), l.State("PENDING"), l.ClosedAtIsNil(), l.CutAtIsNil()).Only(ctx)
	if err != nil { return err }
	if err := j.closeSources(ctx, tx, cut); err != nil { return err }
	if err := j.bumpEpochs(ctx, tx); err != nil { return err }
	stamp := j.at.UTC()
	if _, err = tx.HcmPerExitCurrent.UpdateOne(cut).Where(l.Version(cut.Version), l.CutAtIsNil(), l.State("PENDING")).SetCutAt(stamp).AddVersion(1).Save(ctx); err != nil { return err }
	return tx.HcmPerDelivery.UpdateOne(task).Where(d.Version(task.Version), d.State("PENDING"), d.NextAtLTE(j.at)).SetState("SUCCESS").SetReceiptKey(fmt.Sprintf("exit-cut-ack-%d", task.ID)).SetReceiptRef(fmt.Sprintf("exit-cut-proof-%d", task.ID)).AddAttempt(1).AddVersion(1).Exec(ctx)
}

// closeSources 只结束目标雇佣的链接及依据，其他工作或独立来源保持有效。
func (j *exitCutJob) closeSources(ctx context.Context, tx *ent.Tx, cut *ent.HcmPerExitCurrent) error {
	links, err := tx.HcmPerAccessLink.Query().Where(l.TenantID(cut.TenantID), l.BookID(cut.BookID), l.EmploymentID(cut.EmploymentID), l.EndedAtIsNil()).ForUpdate().All(ctx)
	if err != nil { return err }
	for _, row := range links {
		others, e := tx.HcmPerAccessLink.Query().Where(l.TenantID(row.TenantID), l.BookID(row.BookID), l.Kind(row.Kind), l.GrantRowID(row.GrantRowID), l.EmploymentIDNEQ(cut.EmploymentID), l.EndedAtIsNil()).Exist(ctx)
		if e != nil { return e }
		if err = j.endBasis(ctx, tx, row, cut, others); err != nil { return err }
		if err = tx.HcmPerAccessLink.UpdateOne(row).Where(l.Version(row.Version), l.EndedAtIsNil()).SetEndedAt(j.at.UTC()).AddVersion(1).Exec(ctx); err != nil { return err }
	}
	return nil
}

// endBasis 结束目标依据；没有其他工作来源时才撤销原授权。
func (j *exitCutJob) endBasis(ctx context.Context, tx *ent.Tx, row *ent.HcmPerAccessLink, cut *ent.HcmPerExitCurrent, shared bool) error {
	if _, err := tx.HcmPerGrantBasis.Update().Where(b.TenantID(row.TenantID), b.BookID(row.BookID), b.AccessLinkID(row.ID), b.Or(b.EndAtIsNil(), b.EndAtGT(j.at))).SetEndAt(j.at.UTC()).AddVersion(1).Save(ctx); err != nil { return err }
	if shared { return nil }
	switch row.Kind {
	case "ASSIGNMENT":
		if _, err := tx.HcmAssignment.Update().Where(a.TenantID(row.TenantID), a.BookID(row.BookID), a.ID(row.GrantRowID), a.RevokedAtIsNil()).SetRevokedAt(j.at.UTC()).AddVersion(1).Save(ctx); err != nil { return err }
	}
	_ = cut
	return nil
}

// bumpEpochs 同一账号多份授权只升代一次。
func (j *exitCutJob) bumpEpochs(ctx context.Context, tx *ent.Tx) error {
	for _, user := range j.users {
		if _, err := tx.HcmAccountEpoch.UpdateOneID(int64(user)).SetInvalidatedAt(j.at.UTC()).AddVersion(1).Save(ctx); err != nil { return err }
	}
	_, err := tx.Membership.Query().Where(membership.UserIDIn(j.users...)).IDs(ctx)
	return err
}

var _ = p.FieldPersonKey
