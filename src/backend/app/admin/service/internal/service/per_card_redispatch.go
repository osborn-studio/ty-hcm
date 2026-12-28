// 换卡失权重派始终沿用原单，核对来源和核看凭据不得跨代复用。
package service

import (
	"fmt"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
)

// finishReassessment 已关闭原代，能立即找到合格替补时在同一命令复开。
func (c *cardConfirm) finishReassessment(cmd *ent.HcmCommand, decision string) error {
	state := cardRetiredState(decision)
	if decision == "REASSIGN" {
		row, err := c.session.PendingCard(c.person)
		if err != nil || row == nil || row.ID != c.review || row.State != "BLOCKED" {
			return roles.ErrConflict
		}
		next, err := replacementPool(c.session, c.person, row)
		if err != nil {
			return err
		}
		// 无替补时保留受阻代，后续补权无需原核对人参与。
		if len(next) == 0 {
			state = "BLOCKED"
		} else if err = publishReplacement(c.session, row, next); err != nil {
			return err
		}
	}
	return c.session.FinishCommand(cmd, &cardReassessReply{State: state})
}

// replacementPool 只有当前申请依据仍有效才能向替补派件。
func replacementPool(s *directory.ProfileSession, person int64, row *ent.HcmPerReview) ([]data.CardSource, error) {
	parties, err := s.CardPartiesFor(person, row)
	if err != nil {
		return nil, err
	}
	checks := cardChecks{session: s, target: directory.ProfileTarget{Person: person}}
	payload, err := checks.payload(s.Context(), s.Tx(), row.RevisionID)
	if err != nil {
		return nil, err
	}
	now, err := checks.current(s.Context(), s.Tx(), row, payload)
	if err != nil || !sameCardSubmission(payload, now) {
		return nil, err
	}
	// 全团队只取一次委托，候选逐个在内存内筛选。
	candidates := s.CardCheckers(now.subject, row.ActorKey, now.works)
	repo := cardProduction{checkers: candidates, workIDs: profileWorkIDs(now.works)}
	return repo.cardSources(row, parties), nil
}

// refreshCardPool 原核对人可触发失权回收，新获完整权限的人可触发恢复。
func refreshCardPool(s *directory.ProfileSession, person int64, row *ent.HcmPerReview) (*ent.HcmPerReview, error) {
	next, err := replacementPool(s, person, row)
	if err != nil || next == nil {
		return nil, err
	}
	eligible := includesChecker(next, s.Operator())
	// 只允许失权原人或新合格人触发。仍有旧来源时不打断正在办理的人。
	if row.State == "PENDING" {
		ready, err := staleCardPool(s, row, next, eligible)
		if err != nil || !ready {
			return nil, err
		}
	} else if !eligible || len(next) == 0 {
		return nil, nil
	}
	// 写入恢复命令后仍只向新代获权人返回待核信息。
	if err = recordReplacement(s, person, row, next); err != nil {
		return nil, err
	}
	if !eligible {
		return nil, nil
	}
	return row, nil
}

// recordReplacement 将换代、派发或受阻与受理记录置于同一事务。
func recordReplacement(s *directory.ProfileSession, person int64, row *ent.HcmPerReview, next []data.CardSource) error {
	key := fmt.Sprintf("card:%d:%d:%d", row.ID, row.Generation, row.Version)
	req := cardRequestIn{session: s, body: key, person: person}.of(key, "PER_CARD_REASSESS")
	cmd, err := s.Record(req, "PENDING", "ACCEPTED")
	if err != nil {
		return err
	}
	if err = replaceStalePool(s, person, row, next); err != nil {
		return err
	}
	state := "REASSIGNED"
	if row.State == "BLOCKED" {
		state = "BLOCKED"
	}
	return s.FinishCommand(cmd, &cardReassessReply{State: state})
}

// includesChecker 登录身份及绑定都必须属于筛选后的独立来源。
func includesChecker(next []data.CardSource, o data.EntryOperator) bool {
	for _, g := range next {
		if g.Member == int64(o.Actor.MembershipID) && g.Binding == o.Binding && g.Actor == o.Person {
			return true
		}
	}
	return false
}

// staleCardPool 只要旧池仍有一个合格来源就不因新人打开列表而打断办理。
func staleCardPool(s *directory.ProfileSession, row *ent.HcmPerReview, next []data.CardSource, eligible bool) (bool, error) {
	rows, err := s.Tx().HcmPerTaskPool.Query().Where(pool.TenantID(row.TenantID), pool.BookID(row.BookID),
		pool.ReviewID(row.ID), pool.Generation(row.Generation), pool.ClosedAtIsNil()).All(s.Context())
	if err != nil {
		return false, err
	}
	o := s.Operator()
	for _, old := range rows {
		if old.ActorKey == o.Person && old.MemberID == int64(o.Actor.MembershipID) && old.BindingID == o.Binding {
			eligible = true
		}
		// 授权范围和代次均未变化的原人仍有办理资格。
		for _, g := range next {
			if old.ActorKey == g.Actor && old.MemberID == g.Member && old.BindingID == g.Binding && old.SourceKey == g.Source &&
				old.BasisDigest == g.Basis && cardPoolPrincipal(old) == g.Principal {
				return false, nil
			}
		}
	}
	return eligible, nil
}

// replaceStalePool 无人再能接旧代时关闭旧来源、重算下一代摘要。
func replaceStalePool(s *directory.ProfileSession, person int64, row *ent.HcmPerReview, next []data.CardSource) error {
	if row.State == "PENDING" {
		if err := data.CloseCardPool(s.Context(), s.Tx(), row, s.Now()); err != nil {
			return err
		}
		row.Generation++
		var err error
		next, err = replacementPool(s, person, row)
		if err != nil {
			return err
		}
	}
	return publishReplacement(s, row, next)
}

// publishReplacement 升代或解除受阻、清空旧证明、下发新来源全部成功才提交。
func publishReplacement(s *directory.ProfileSession, row *ent.HcmPerReview, next []data.CardSource) error {
	state := "PENDING"
	if len(next) == 0 {
		state = "BLOCKED"
	}
	updated, err := s.Tx().HcmPerReview.UpdateOneID(row.ID).Where(rv.TenantID(row.TenantID), rv.BookID(row.BookID),
		rv.Version(row.Version), rv.State(row.State), rv.DecidedAtIsNil()).SetState(state).SetGeneration(row.Generation).
		ClearProofID().ClearSourceKey().ClearPhotoState().AddVersion(1).SetUpdatedAt(s.Now()).Save(s.Context())
	if err != nil {
		return err
	}
	row.State = updated.State
	// 受阻代没有可用来源，待补权后再下发。
	if state == "BLOCKED" {
		return nil
	}
	return data.IssueCardPool(s.Context(), s.Tx(), updated, next)
}
