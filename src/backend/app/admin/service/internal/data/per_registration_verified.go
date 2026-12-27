// 核实完成后在原事务交给档案关联方。临时登记不能据此推定存在正式人员。
package data

import (
	"context"
	"errors"

	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// ErrPERDependency 表示本次办理必需的协作方尚未接入，统一返回 PER_UNAVAILABLE。
var ErrPERDependency = errors.New("人员办理依赖未就绪")

// VerifiedEntry 版本取自登记更新结果，修订取当前原单，不从页面取得。
type VerifiedEntry struct {
	ID       int64 // 登记标识
	Version  int64 // 已核准的登记新版本
	Revision int64 // 同一原单当前修订
}

// EntryAssociation 由 0034 必接。锁内确认新人尚无档案才能跳过关联，已有档案须关联后才可成功。
type EntryAssociation func(context.Context, *ent.Tx, VerifiedEntry) error

// AssociateEntry 只使用办理事务核实的原登记和版本。尚无正式档案的本人保留登记主体。
func AssociateEntry(tenant uint32) EntryAssociation {
	return func(ctx context.Context, tx *ent.Tx, v VerifiedEntry) error {
		link := perstore.DocketLink{Tenant: int64(tenant), Registration: v.ID, Version: v.Version, Revision: v.Revision}
		return link.Associate(ctx, tx)
	}
}

// verifyIssued 原单、入口与办理登记已齐备后才允许关联正式档案。
func (v EntryIssue) verifyIssued(ctx context.Context, tx *ent.Tx) error {
	a := v.Registration
	row, err := tx.HcmPerRegistration.Query().Where(g.TenantID(int64(a.Tenant)), g.IssueBookID(a.Book), g.RegKey(a.Key),
		g.CaseID(a.Case), g.SubjectKey(a.Subject), g.State("ACCEPTED"), g.AliasIDIsNil()).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	saved, err := tx.HcmPerRegistration.UpdateOne(row).Where(g.Version(row.Version)).SetState("VERIFIED").SetVerifiedRef(a.VerifiedRef).AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	return a.associate(ctx, tx, saved, v.Revision)
}

// associate 开户与改归属共用同一交接位置，回调失败须由命令事务整体回滚。
func (a EntryRegistration) associate(ctx context.Context, tx *ent.Tx, row *ent.HcmPerRegistration, revision int64) error {
	if row.State != "VERIFIED" || row.VerifiedRef == nil || *row.VerifiedRef != a.VerifiedRef || row.CaseID == nil || *row.CaseID != a.Case || revision <= 0 {
		return accountwrite.ErrConflict
	}
	// 是否有档案只能由已接入的关联方判定。
	if a.AfterVerified == nil {
		return ErrPERDependency
	}
	return a.AfterVerified(ctx, tx, VerifiedEntry{ID: row.ID, Version: row.Version, Revision: revision})
}

// currentRevision 本人归属核实可能早于或晚于换版，只使用本次办理时的原单指针。
func (a EntryRegistration) currentRevision(ctx context.Context, tx *ent.Tx) (int64, error) {
	root, err := tx.HcmCase.Query().Where(c.ID(a.Case), c.TenantID(int64(a.Tenant)), c.BookID(a.Book), c.BusinessCode("PER")).ForUpdate().Only(ctx)
	if err != nil {
		return 0, err
	}
	return tx.HcmRevision.Query().Where(r.TenantID(root.TenantID), r.BookID(root.BookID), r.CaseID(root.ID), r.RevisionNo(root.CurrentNo)).ForUpdate().OnlyID(ctx)
}
