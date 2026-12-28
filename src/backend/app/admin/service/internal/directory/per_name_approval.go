// 审批与执行前的同名组复核按最新全集重算，变化即升代重派，缺核对人提示补人。
package directory

import (
	"errors"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// ErrNameReviewersMissing 明确区分没有合格核对人和其他状态冲突，页面据此提示补人。
var ErrNameReviewersMissing = errors.New("同名核对缺少合格核对人")

// entryNameCurrent 最新候选全集和匹配结论，仅在当前事务内使用。
type entryNameCurrent struct {
	match   data.EntryNameMatch   // 最新匹配结论
	set     perstore.CandidateSet // 最新候选全集摘要输入
	present bool                  // 是否有可复核的姓名证件
}

// namesReady 核对当前代次每个候选，候选变化或补人重试均升代重派后再由原步骤续办。
func (t *approvalTicket) namesReady() error {
	t.nameReissue = false
	op := perstore.Takeover{Docket: t.owners.docket, Aliases: t.aliases, At: t.Now, InProgress: data.FirstDockets}
	if err := op.ReadNames(t.ctx, t.Tx); err != nil {
		return err
	}
	if err := t.checkHandlerScope(&op); err != nil {
		return err
	}
	cur, err := t.latestEntryNames()
	if err != nil {
		return err
	}
	if cur.present {
		stale, err := t.entryNamesStale(&op, cur)
		if err != nil {
			return err
		}
		if stale {
			return t.planNameReissue(&op, cur, true)
		}
	}
	if len(op.Names) > 0 && !allNamePassed(op.Names) {
		if !cur.present {
			return ErrConflict
		}
		return t.planNameReissue(&op, cur, false)
	}
	return t.requirePassedNames(&op)
}

// entryMatch 按最新密封资料重建当前代同组结论，不读明文也不写证据。
func (t *approvalTicket) entryMatch(op *perstore.Takeover) (data.EntryNameMatch, bool, error) {
	store := t.nameStore()
	m, ok, err := store.EntryNameMatchFor(t.ctx, t.Tx, op.Docket)
	if err != nil || m.State == "CONFLICT" {
		return data.EntryNameMatch{}, true, ErrConflict
	}
	return m, ok, nil
}

// latestEntryNames 只读重建最新候选全集，未接资料仓储时保持旧口径。
func (t *approvalTicket) latestEntryNames() (entryNameCurrent, error) {
	store := t.nameStore()
	if store.Keys == nil {
		return entryNameCurrent{}, nil
	}
	match, set, present, err := store.EntryNameCurrent(t.ctx, t.Tx, t.owners.docket, t.Now)
	if err != nil {
		return entryNameCurrent{}, ErrConflict
	}
	return entryNameCurrent{match: match, set: set, present: present}, nil
}

// entryNamesStale 按最新全集比对冻结摘要，任何版本、归属、别名、工作或照片差异都视为变化。
func (t *approvalTicket) entryNamesStale(op *perstore.Takeover, cur entryNameCurrent) (bool, error) {
	frozen, err := op.FrozenNames(t.ctx, t.Tx)
	if err != nil {
		return true, nil
	}
	h := perstore.FirstMatch{Outcome: cur.match.State, People: cur.match.People, Source: frozen.Source,
		Version: frozen.Version, Set: cur.set, HasSet: true}
	if err := op.ConfirmNames(t.ctx, t.Tx, h, frozen); err != nil {
		return true, nil
	}
	return false, nil
}

// allNamePassed 仅异人结论可续办，同人退回和未核完都须停止。
func allNamePassed(rows []*ent.HcmPerReview) bool {
	for _, r := range rows {
		if !nameReviewPassed(r) {
			return false
		}
	}
	return true
}

// requirePassedNames 逐行复核核对人回避和代理人资格。
func (t *approvalTicket) requirePassedNames(op *perstore.Takeover) error {
	for _, r := range op.Names {
		if !nameReviewPassed(r) || r.CheckActorKey == nil || t.owners.excluded(*r.CheckActorKey, t.aliases) {
			return ErrConflict
		}
		if r.CheckPrincipalKey != nil && t.owners.excluded(*r.CheckPrincipalKey, t.aliases) {
			return ErrConflict
		}
	}
	return nil
}

// planNameReissue 先核当前合格核对人及有效池，再决定等待、提示补人或写事务升代重派。
func (t *approvalTicket) planNameReissue(op *perstore.Takeover, cur entryNameCurrent, stale bool) error {
	reviewers, err := t.nameReissueSources(cur)
	if err != nil {
		return err
	}
	if !stale {
		waiting, err := t.qualifiedNamePool(op, reviewers)
		if err != nil || waiting {
			return ErrConflict
		}
	}
	t.nameReissue = true
	return nil
}

// nameReissueSources 最新组需要逐个核对时必须有当前合格的独立来源，否则提示补人。
func (t *approvalTicket) nameReissueSources(cur entryNameCurrent) ([]perstore.NameSource, error) {
	if cur.match.State != "CANDIDATES" || len(cur.match.People) == 0 {
		return nil, nil
	}
	store := t.nameStore()
	if store.Reviewers == nil {
		return nil, ErrNameReviewersMissing
	}
	rows, err := store.Reviewers(t.ctx, t.Tx, data.NameDispatch{Docket: t.owners.docket, Set: cur.set, At: t.Now})
	if err != nil {
		return nil, ErrConflict
	}
	if len(rows) == 0 {
		return nil, ErrNameReviewersMissing
	}
	return rows, nil
}

// qualifiedNamePool 已有有效池且池来源仍合格时只等待，不重复升代。
func (t *approvalTicket) qualifiedNamePool(op *perstore.Takeover, reviewers []perstore.NameSource) (bool, error) {
	if len(op.Names) == 0 || len(reviewers) == 0 {
		return false, nil
	}
	ids := make([]int64, 0, len(op.Names))
	for _, row := range op.Names {
		ids = append(ids, row.ID)
	}
	d := t.owners.docket
	pools, err := t.Tx.HcmPerTaskPool.Query().Where(p.TenantID(d.TenantID), p.BookID(d.BookID), p.ReviewIDIn(ids...),
		p.Generation(int32(d.MatchEpoch)), p.ClosedAtIsNil()).All(t.ctx)
	if err != nil {
		return false, err
	}
	valid := map[string]bool{}
	for _, src := range reviewers {
		valid[poolSignature(int64(src.Actor.MemberID), src.Actor.BindingID, src.Actor.PersonKey, src.Source)] = true
	}
	for _, row := range pools {
		if valid[poolSignature(row.MemberID, row.BindingID, row.ActorKey, row.SourceKey)] {
			return true, nil
		}
	}
	return false, nil
}

// poolSignature 以来源成员、绑定、账号和授权来源识别仍合格的有效池。
func poolSignature(member, binding int64, actor, source string) string {
	return fmt.Sprintf("%d/%d/%s/%s", member, binding, actor, source)
}

// reissueNames 同一写事务先记命令再作废旧组、升代并重派，失败整笔回滚。
func (t *approvalTicket) reissueNames(req flow.Request) error {
	if !t.nameReissue {
		return nil
	}
	cmd, err := t.workSession.record(req, fmt.Sprint(t.row.ID), "BLOCKED")
	if err != nil {
		return err
	}
	next, err := t.nameStore().ReissueEntryNames(t.ctx, t.Tx, t.owners.docket, t.Now, cmd.ID)
	if err != nil {
		return ErrConflict
	}
	t.owners.docket = next
	_, err = t.log(cmd, caseRef(t.record.ID), workLog{Revision: t.Value.Number, Receipt: "NAME_REISSUE"})
	return err
}
