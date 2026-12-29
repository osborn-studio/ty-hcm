// 换卡失权重派始终沿用原单，核对来源和核看凭据不得跨代复用。
package service

import (
	"errors"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
)

// finishReassessment 重评后再次使用本事务的原单和代次，读库出错必须回滚。
func (c *cardConfirm) finishReassessment(cmd *ent.HcmCommand, decision string) error {
	state := cardRetiredState(decision)
	if decision == "REASSIGN" {
		row, err := c.session.PendingCard(c.person)
		if err != nil {
			return err
		}
		if row == nil || row.ID != c.review || row.State != "BLOCKED" {
			return roles.ErrConflict
		}
		plan, err := replacementPool(c.session, c.person, row)
		if err != nil {
			return err
		}
		// 已经升代，无候选时只需保留受阻状态。
		state, err = plan.apply(c.session, row)
		if err != nil {
			return err
		}
	}
	return c.session.FinishCommand(cmd, &cardReassessReply{State: state})
}

// cardReplacement 将原申请是否失效与暂时找不到候选分开。
type cardReplacement struct {
	valid   bool              // 冻结依据是否仍可使用
	sources []data.CardSource // 当前独立核对来源
	works   []int64           // 升代需按原工作集重建来源摘要
}

// reviewCardQueue 核对人仍在原池时也要复查经办和原申请，依据未变才保留原代。
func reviewCardQueue(s *directory.ProfileSession, person int64, row *ent.HcmPerReview) (*ent.HcmPerReview, error) {
	_, err := s.CurrentCardSource(person, row)
	if errors.Is(err, roles.ErrForbidden) {
		// 只有入池资格不符才尝试重派，后续读写错误必须交给外层回滚。
		return refreshCardPool(s, person, row)
	}
	if err != nil {
		return nil, err
	}
	_, valid, err := readCardSubmission(s, person, row)
	if err != nil {
		return nil, err
	}
	if !valid {
		return nil, recordReplacement(s, person, row, cardReplacement{valid: false})
	}
	return row, nil
}

// readCardSubmission 列表、重派和原照核看都用当前事务中的事实比对原申请。
func readCardSubmission(s *directory.ProfileSession, person int64, row *ent.HcmPerReview) (cardNow, bool, error) {
	checks := cardChecks{session: s, target: directory.ProfileTarget{Person: person}}
	payload, err := checks.payload(s.Context(), s.Tx(), row.RevisionID)
	if err != nil {
		return cardNow{}, false, err
	}
	now, err := checks.current(s.Context(), s.Tx(), row, payload)
	if err != nil {
		return cardNow{}, false, err
	}
	return now, sameCardSubmission(payload, now), nil
}

// requireCardSubmission 原照读取和回执不办理结单，无法证明原申请有效就拒绝。
func requireCardSubmission(s *directory.ProfileSession, person int64, row *ent.HcmPerReview) error {
	_, valid, err := readCardSubmission(s, person, row)
	if err == nil && !valid {
		return roles.ErrForbidden
	}
	return err
}

// replacementPool 只有事实全部读出，才允许判断原申请或筛选替补。
func replacementPool(s *directory.ProfileSession, person int64, row *ent.HcmPerReview) (cardReplacement, error) {
	parties, err := s.CardPartiesFor(person, row)
	if err != nil {
		return cardReplacement{}, err
	}
	now, valid, err := readCardSubmission(s, person, row)
	if err != nil {
		return cardReplacement{}, err
	}
	// 失效时仍要核实是否由合格替补触发，不向无关人开放结单。
	candidates, err := s.CardCheckers(now.subject, row.ActorKey, now.works)
	if err != nil {
		return cardReplacement{}, err
	}
	repo := cardProduction{checkers: candidates, workIDs: profileWorkIDs(now.works)}
	return cardReplacement{valid: valid, sources: repo.cardSources(row, parties), works: repo.workIDs}, nil
}

// refreshCardPool 原核对人可触发失权回收，新获完整权限的人可触发恢复。
func refreshCardPool(s *directory.ProfileSession, person int64, row *ent.HcmPerReview) (*ent.HcmPerReview, error) {
	plan, err := replacementPool(s, person, row)
	if err != nil {
		return nil, err
	}
	eligible := includesChecker(plan.sources, s.Operator())
	ready := eligible
	if row.State == "PENDING" {
		// 原申请失效时不存在可保留的旧来源。
		live := plan.sources
		if !plan.valid {
			live = nil
		}
		ready, err = staleCardPool(s, row, live, eligible)
	}
	if err != nil || !ready {
		return nil, err
	}
	// 失效和回收结果均不返回旧明细。
	if err = recordReplacement(s, person, row, plan); err != nil || !eligible || !plan.valid {
		return nil, err
	}
	return row, nil
}

// recordReplacement 将失效、换代或受阻与受理记录置于同一事务。
func recordReplacement(s *directory.ProfileSession, person int64, row *ent.HcmPerReview, plan cardReplacement) error {
	key := fmt.Sprintf("card:%d:%d:%d", row.ID, row.Generation, row.Version)
	req := cardRequestIn{session: s, body: key, person: person}.of(key, "PER_CARD_REASSESS")
	cmd, err := s.Record(req, "PENDING", "ACCEPTED")
	if err != nil {
		return err
	}
	state, err := plan.apply(s, row)
	if err != nil {
		return err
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

// apply 失效直接终结；有效申请只在旧池存在时升代并重算已核来源摘要。
func (plan cardReplacement) apply(s *directory.ProfileSession, row *ent.HcmPerReview) (string, error) {
	if !plan.valid {
		return "INVALID", data.InvalidateCardReview(s.Context(), s.Tx(), row, s.Now())
	}
	if row.State == "PENDING" {
		if err := data.CloseCardPool(s.Context(), s.Tx(), row, s.Now()); err != nil {
			return "", err
		}
		row.Generation++
		plan.renewBasis(row)
	} else if len(plan.sources) == 0 {
		return "BLOCKED", nil
	}
	// 新池写入成功后按实际状态回填受理结果。
	if err := publishReplacement(s, row, plan.sources); err != nil {
		return "", err
	}
	if row.State == "BLOCKED" {
		return "BLOCKED", nil
	}
	return "REASSIGNED", nil
}

// renewBasis 仅代次变化，复用锁内完整工作与权限读取结果。
func (plan cardReplacement) renewBasis(row *ent.HcmPerReview) {
	for i, g := range plan.sources {
		plan.sources[i].Basis = profileDigest(row.ID, row.Generation, plan.works, g.Source)
	}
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

// reviewCardReplacement 独立处置不变更核对资格，有效原池仍可接单时拒绝重派。
func reviewCardReplacement(s *directory.ProfileSession, person int64, row *ent.HcmPerReview) (directory.CardReviewPlan, error) {
	plan, err := replacementPool(s, person, row)
	if err != nil {
		return directory.CardReviewPlan{}, err
	}
	if !plan.valid {
		return directory.CardReviewPlan{}, roles.ErrConflict
	}
	// 已挂起组无需再关闭来源。
	if row.State == "PENDING" {
		stale, err := staleCardPool(s, row, plan.sources, true)
		if err != nil {
			return directory.CardReviewPlan{}, err
		}
		if !stale {
			return directory.CardReviewPlan{}, roles.ErrConflict
		}
	}
	// 原单核准依据和工作集合不变才沿用已有换代实现。
	return directory.CardReviewPlan{Sources: plan.sources, Apply: func() error {
		_, err := plan.apply(s, row)
		return err
	}}, nil
}
