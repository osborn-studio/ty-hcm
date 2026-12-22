// 重试和租期回查只读原受理，不创建另一组、文件或新指令。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperartifact"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// BatchScope 由已获准的当前会话及原命令构建，不能直接从请求复制。
type BatchScope struct {
	Tenant, Book, Owner, Binding int64     // 企业、账套和原发起人
	Member                       uint32    // 当前成员
	Command                      int64     // 原命令标识
	Digest                       string    // 本次输入的规范摘要
	At                           time.Time // 锁内观察时刻
}

// BatchProgress 仅供内部任务调度，不将文件地址和身份信息暴露给客户端。
type BatchProgress struct {
	ID, Version     int64  // 原批次及其进度版本
	State, Decision string // 当前状态和租期裁决
	Accepted, Files int    // 已受理业务组与已生成文件数量
}

// Progress 复核初始身份之后锁定唯一的已受理批次。
func (q BatchScope) Progress(ctx context.Context, tx *ent.Tx) (BatchProgress, error) {
	if err := q.verify(ctx, tx); err != nil {
		return BatchProgress{}, err
	}
	// 按同一命令与摘要精确锁定。
	row, err := tx.HcmPerBatch.Query().Where(hcmperbatch.TenantID(q.Tenant), hcmperbatch.BookID(q.Book),
		hcmperbatch.CommandID(q.Command), hcmperbatch.OwnerID(q.Owner), hcmperbatch.BindingID(q.Binding),
		hcmperbatch.Digest(q.Digest)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return BatchProgress{}, roles.ErrConflict
	}
	if err != nil {
		return BatchProgress{}, err
	}
	return q.recoverBatch(ctx, tx, row)
}

// verify 绑定被替代、退会及企业变化一律拒绝回查。
func (q BatchScope) verify(ctx context.Context, tx *ent.Tx) error {
	if tx == nil || q.At.IsZero() || q.Tenant <= 0 || q.Tenant > 4294967295 || q.Owner <= 0 || q.Owner > 4294967295 ||
		q.Member == 0 || q.Binding <= 0 || q.Book <= 0 || q.Command <= 0 || !batchDigest.MatchString(q.Digest) {
		return roles.ErrForbidden
	}
	// 原关联已终止就失去原受理读取资格。
	_, err := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.ID(q.Binding), hcmpersonbinding.UserID(q.Owner),
		hcmpersonbinding.BoundAtLTE(q.At), hcmpersonbinding.EndedAtIsNil()).ForShare().Only(ctx)
	if ent.IsNotFound(err) {
		return roles.ErrForbidden
	}
	if err != nil {
		return err
	}
	return q.memberValid(ctx, tx)
}

// memberValid 受理权限不能跟随账号跨企业流动。
func (q BatchScope) memberValid(ctx context.Context, tx *ent.Tx) error {
	_, err := tx.Membership.Query().Where(membership.ID(q.Member), membership.TenantID(uint32(q.Tenant)), membership.UserID(uint32(q.Owner)),
		membership.StatusEQ(membership.StatusActive), membership.DeletedAtIsNil(), membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(q.At)),
		membership.Or(membership.EndAtIsNil(), membership.EndAtGT(q.At))).ForShare().Only(ctx)
	if ent.IsNotFound(err) {
		return roles.ErrForbidden
	}
	return err
}

// recoverBatch 只认持久业务原件，处理中的源文件本身不是已完成回执。
func (q BatchScope) recoverBatch(ctx context.Context, tx *ent.Tx, row *ent.HcmPerBatch) (BatchProgress, error) {
	v := BatchProgress{ID: row.ID, Version: row.Version, State: row.State}
	var err error
	v.Accepted, err = tx.HcmPerGroup.Query().Where(hcmpergroup.TenantID(q.Tenant), hcmpergroup.BookID(q.Book),
		hcmpergroup.BatchID(row.ID), hcmpergroup.RevisionIDNotNil()).Count(ctx)
	if err != nil {
		return BatchProgress{}, err
	}
	// 已清理的文件仍保留受理凭据，不能因取件失效再次生成。
	v.Files, err = tx.HcmPerArtifact.Query().Where(hcmperartifact.TenantID(q.Tenant), hcmperartifact.BookID(q.Book),
		hcmperartifact.BatchID(row.ID), hcmperartifact.KindNEQ("SOURCE")).Count(ctx)
	if err != nil {
		return BatchProgress{}, err
	}
	return v.resolve(row, q.At)
}

// resolve 到期后已存在的结果只能采用，部分办理也不直接判为整批完成。
func (v BatchProgress) resolve(row *ent.HcmPerBatch, at time.Time) (BatchProgress, error) {
	evidence := ""
	if (v.Files > 0 || v.Accepted > 0) && row.LeaseUntil != nil && !row.LeaseUntil.After(at) {
		evidence = "APPLIED"
	}
	decision, err := BatchLease(row.State, row.LeaseUntil, at, evidence)
	if err != nil {
		return BatchProgress{}, err
	}
	// 取件到期后不能重新领取执行权。
	if !at.Before(row.ExpiresAt) && decision == "START" {
		decision = "READ"
	}
	v.Decision = decision
	return v, nil
}
