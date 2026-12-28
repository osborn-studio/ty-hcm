// 原单办理权只在调用方已经取得账号和企业锁的事务内移交。
package perstore

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/flow"
)

// Takeover 保存本次事务内已经核实的办理身份和进度。
type Takeover struct {
	Docket     *ent.HcmPerDocket   // 原上下文，不更新冻结资料。
	Revision   *ent.HcmRevision    // 锁内的当前修订。
	Officer    flow.Actor          // 有处置权的指派人。
	Owner      flow.Actor          // 原经办的历史绑定。
	Next       flow.Actor          // 被重新核权的现经办。
	Cause      string              // 由当前身份和权限推导的原因。
	ReasonID   int64               // 同命令的密封处置说明。
	Aliases    map[string]string   // 整个企业的已核准别名。
	At         time.Time           // 当前事务时刻。
	Basis      string              // 原人、进度、依据和指派说明的摘要。
	Parties    Parties             // 同根参与链。
	NameDigest string              // 接手后新核查组的当前候选摘要。
	Names      []*ent.HcmPerReview // 当前同名组。
	NameBasis  string              // 最新有序集合摘要，绑定接手预览。
	fresh      *takeoverNames      // 只由本事务的核准来源生成。
	priorNames []*ent.HcmPerReview // 失效组仅用于追溯历次核对双方。
	Reviewers  []NameSource        // 真实候选资格。
	Released   bool                // 已核实旧修订释放。
	Confirmed  bool                // 已有实际到岗确认。
	CrossScope bool                // 接手人覆盖触发转办的所有冲突门店。
	Stores     []int64             // 含候选当前可核实的全部冲突店。
	InProgress DocketFilter        // 与组织依赖、资料变更共用在办判定。
	// NameCopies 新代核对行落库后复制本任务原件并回写照片状态。
	NameCopies func(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, rows []*ent.HcmPerReview) error
	delta      takeoverDelta // 仅成功校验后可提交。
}

// Prepare 在预览和写入时用同一套判定，不把经过判定的结果交给客户端。
func (s *Takeover) Prepare() error {
	row, r := s.Docket, s.Revision
	lease := takeoverLease{owner: s.Owner, version: row.Version, ownerEpoch: row.OwnerEpoch, fillEpoch: row.FillEpoch}
	q := takeoverInput{current: lease, expected: lease, kind: r.FormKey, stage: row.Stage, approval: r.ApprovalState,
		fillMode: row.FillMode, employee: row.SubjectKey, candidate: s.Next, aliases: s.Aliases, cause: s.Cause,
		authorized: true, qualified: true, historyVerified: len(s.Parties.Handlers) > 0, changeClear: !s.Parties.Unresolved, outcomeKnown: s.known(),
		confirmed: s.Confirmed, approvers: s.Parties.Approvers, releaseVerified: s.Released, conflictScope: s.CrossScope}
	// 退回另开草稿时从上一版核实结束依据，不能靠新稿状态绕过。
	if r.PreviousID != nil && r.ApprovalState == "DRAFT" && row.Stage == "RETURNED" {
		q.approval = "RETURNED"
	}
	s.reviewers(&q, s.priorNames)
	s.reviewers(&q, s.Names)
	// 处置人不能自行认定原办理资格丧失。
	if q.root(s.Officer.PersonKey) == q.root(q.employee) || s.excludes(s.Officer.PersonKey) {
		return flow.ErrForbidden
	}
	var err error
	s.delta, err = decideTakeover(q)
	if s.fresh != nil && s.fresh.changed {
		s.delta.recheckNames = true
	}
	return err
}

// reviewers 回避整组实际核对人及其被代理人。
func (s *Takeover) reviewers(q *takeoverInput, rows []*ent.HcmPerReview) {
	for _, v := range rows {
		if v.CheckActorKey != nil {
			q.reviewers = append(q.reviewers, *v.CheckActorKey)
		}
		if v.CheckPrincipalKey != nil {
			q.reviewers = append(q.reviewers, *v.CheckPrincipalKey)
		}
	}

}

// Save 使用原绑定及三项版本精确匹配，任何失败由命令事务整笔回滚。
func (s *Takeover) Save(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand) error {
	row, next := s.Docket, s.delta.next
	// 更新范围不含材料、模式、原步骤与原修订。
	u := tx.HcmPerDocket.UpdateOne(row).Where(d.TenantID(row.TenantID), d.BookID(row.BookID), d.RevisionID(row.RevisionID),
		d.Version(row.Version), d.OwnerBindingID(row.OwnerBindingID), d.OwnerMember(row.OwnerMember), d.OwnerEpoch(row.OwnerEpoch), d.FillEpoch(row.FillEpoch)).
		SetOwnerMember(int64(next.owner.MemberID)).SetOwnerBindingID(next.owner.BindingID).SetOwnerEpoch(next.ownerEpoch).
		SetFillEpoch(next.fillEpoch).SetVersion(next.version).SetUpdatedAt(s.At)
	// 仅代录时变更实际填写人。
	if s.delta.transferWriter {
		u.SetWriterRef(fmt.Sprint(next.owner.BindingID))
	}
	// 原结论须整组换代，更新前验证本组代次。
	if s.delta.recheckNames {
		u.Where(d.MatchEpoch(row.MatchEpoch)).AddMatchEpoch(1)
	}
	return s.updateOwner(ctx, tx, cmd, u)
}

// updateOwner 更新版本后追加经办身份，任何一项不符则整笔回滚。
func (s *Takeover) updateOwner(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, u *ent.HcmPerDocketUpdateOne) error {
	if err := u.Exec(ctx); err != nil {
		if ent.IsNotFound(err) {
			return flow.ErrConflict
		}
		return err
	}
	if err := s.involvement(ctx, tx, cmd); err != nil {
		return err
	}
	return s.refreshNames(ctx, tx, cmd)
}

// involvement 追加本代参与人，保留原经办的历史身份。
func (s *Takeover) involvement(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand) error {
	row := s.Docket
	return tx.HcmPerInvolvement.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetCaseID(row.CaseID).
		SetRootCaseID(row.RootCaseID).SetRevisionID(row.RevisionID).SetRoleCode("TAKEOVER").SetCommandID(cmd.ID).SetReasonRef(s.ReasonID).
		SetMemberID(int64(s.Officer.MemberID)).SetBindingID(s.Officer.BindingID).SetActorKey(s.Officer.PersonKey).
		SetRoleMemberID(int64(s.Next.MemberID)).SetRoleBindingID(s.Next.BindingID).SetRolePersonKey(s.Next.PersonKey).
		SetOwnerEpoch(s.delta.next.ownerEpoch).SetBasisDigest(s.Basis).Exec(ctx)
}
