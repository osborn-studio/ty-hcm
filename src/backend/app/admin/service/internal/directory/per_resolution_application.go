// 合拆核实在真实原单和双方企业范围内完成，写入、审批和接手均由原命令办理。
package directory

import (
	"context"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ResolutionApplication 核准后的原清单、当面临时输入和本次原件核看来源。
type ResolutionApplication struct {
	markers   *data.ResolutionMarkers                                                 // 0019 实际比较，取得双根锁后才取当前标记
	Guards    ResolutionGuards                                                        // 管理交接与其他在办核实
	Materials func(context.Context, *ent.Tx, ResolutionScope, ResolutionReview) error // 双方资料、授权及清单的受控核实
	Operator  data.EntryOperator                                                      // 当前经办或审批人
	Check     ResolutionReview                                                        // 受控资料与核准归属清单
	Route     per.ViewRoute                                                           // 与当前办理一致的核看用途
	Views     ApprovalViews                                                           // 原件核看公共实现
	Raw       []byte                                                                  `json:"-"` // 本次临时比对输入
	Compare   func(int64, []byte) string                                              `json:"-"` // 受控标记比较
}

// WithMarkers 接入资料仓储的真实双标记检查，不沿用上次比对或外部返回的结论。
func (q ResolutionApplication) WithMarkers(store data.SecretRepo, kind string) ResolutionApplication {
	q.markers = &data.ResolutionMarkers{Store: store, Kind: kind}
	q.Compare = nil
	return q
}

// Evaluate 还未取得企业锁时调用，任何错误都必须清空当面输入。
func (q ResolutionApplication) Evaluate(ctx context.Context, tx *ent.Tx) (ResolutionPlan, error) {
	defer clear(q.Raw)
	k, o := q.Check, q.Operator
	if int64(o.Actor.TenantID) != k.Tenant || o.Actor.BookID != k.Book || !o.At.Equal(k.At) || !k.historyMatches() {
		return ResolutionPlan{}, roles.ErrForbidden
	}
	rev := k.History[0].RevisionID
	// 锁定两份档案的完整账号范围，再从原单重建办理身份。
	if err := o.Lock(ctx, tx, rev, []int64{k.From.ID, k.To.ID}); err != nil {
		return ResolutionPlan{}, err
	}
	x := &workSession{ctx: ctx, Editor: roles.Editor{Tx: tx, Actor: o.Actor}}
	t, err := x.reviewParties(rev)
	if err != nil {
		return ResolutionPlan{}, err
	}
	return q.evaluateLocked(t)
}

// evaluateLocked 由同一个已取审批锁的原流程复用，未明提交仅回查。
func (q ResolutionApplication) evaluateLocked(t *approvalTicket) (ResolutionPlan, error) {
	defer clear(q.Raw)
	if err := q.parties(t); err != nil {
		return ResolutionPlan{}, err
	}
	if err := q.Check.executionResult(t); err != nil {
		return ResolutionPlan{}, err
	}
	if state := q.Check.currentResult(); state != "" {
		return ResolutionPlan{State: state}, nil
	}
	return q.checkPair(t)
}

// checkPair 进入双根核实后，先排除新事实和冲突，再读取原件。
func (q *ResolutionApplication) checkPair(t *approvalTicket) (ResolutionPlan, error) {
	k := &q.Check
	pair := data.ResolutionPair{Tenant: k.Tenant, From: k.From.ID, To: k.To.ID, Kind: k.Kind}
	facts, err := data.LockResolutionPair(t.ctx, t.Tx, pair)
	if err != nil {
		return ResolutionPlan{}, err
	}
	if err = q.verifyPair(t, facts); err != nil {
		return ResolutionPlan{}, err
	}
	// 合并后新事实和原单冲突均优先阻止进入原件核看。
	if k.clearance != clearPair {
		return ResolutionPlan{State: "BLOCKED", BlockingRevision: facts.BlockingRevision}, nil
	}
	if state := k.gate(); state != "" {
		return ResolutionPlan{State: state}, nil
	}
	if err = q.originals(t); err != nil {
		return ResolutionPlan{}, err
	}
	return q.checkMarkers(t, pair)
}

// checkMarkers 原件和审批资格均已核实后，再在本事务取双方的标记。
func (q *ResolutionApplication) checkMarkers(t *approvalTicket, pair data.ResolutionPair) (ResolutionPlan, error) {
	k := &q.Check
	var err error
	if q.markers != nil && k.needsProof() && len(q.Raw) > 0 {
		q.Compare, err = q.markers.Compare(t.ctx, t.Tx, pair)
		if err != nil {
			return ResolutionPlan{}, err
		}
	}
	return k.VerifyInPerson(q.Raw, q.Compare), nil
}

// parties 经办以当前指派为准，实际提交和批准从各自不可变凭据复验。
func (q *ResolutionApplication) parties(t *approvalTicket) error {
	k := &q.Check
	h, ok := t.currentHandler()
	// 原审批使用 PENDING 表示本轮仍有未决定的审批步。
	stage := t.row.ApprovalState
	if stage == "PENDING" {
		stage = "APPROVING"
	}
	if !ok || t.row.FormKey != "resolution" || t.owners.docket.Kind != "RESOLUTION" || stage != k.Step {
		return roles.ErrConflict
	}
	if err := q.verifyParticipant(t, h); err != nil {
		return err
	}
	// 后续复核均使用原单历任和本次会话重新确定的核看记录。
	k.Handlers = slices.Collect(maps.Keys(t.owners.people))
	k.From.Viewed, k.To.Viewed = false, false
	archive := ProfileArchive{Ctx: t.ctx, Tx: t.Tx}
	k.Aliases, k.Submission, k.Archive = t.aliases, archive, archive
	return nil
}

// verifyParticipant 发起人须为当前经办，审批人和委托人均须排除历任经办。
func (q *ResolutionApplication) verifyParticipant(t *approvalTicket, h flow.Actor) error {
	k, o := &q.Check, q.Operator
	if k.Step == "DRAFT" {
		if h.BindingID != o.Binding || h.PersonKey != o.Person || h.MemberID != o.Actor.MembershipID || k.Maker.Actor != o.Person || k.Maker.Binding != o.Binding || k.Maker.Member != int64(o.Actor.MembershipID) {
			return roles.ErrForbidden
		}
		return nil
	}
	// 代理审批时，委托人也要按自然人排除历任经办。
	g := k.Approver
	if t.owners.excluded(g.Actor, t.aliases) || g.Principal != "" && t.owners.excluded(g.Principal, t.aliases) {
		return roles.ErrForbidden
	}
	if k.Step == "APPROVING" && (g.Binding != o.Binding || g.Actor != o.Person || g.Member != int64(o.Actor.MembershipID)) {
		return roles.ErrForbidden
	}
	return nil
}

// originals 不采信输入中的已看标记，原件权限与展示只由公共核看链判断。
func (q *ResolutionApplication) originals(t *approvalTicket) error {
	k, v := &q.Check, q.Route
	if k.From.Use != "AVAILABLE" && k.To.Use != "AVAILABLE" {
		return nil
	}
	if !q.validView(t) {
		return roles.ErrForbidden
	}
	// 经办核看和审批核看不可共用同一用途的证明。
	if k.Step == "DRAFT" && v.Purpose != "OWNER" || k.Step != "DRAFT" && v.Purpose != "APPROVAL" {
		return roles.ErrForbidden
	}
	if err := q.Views.RequireViewed(t.ctx, t.Tx, v); err != nil {
		return err
	}
	k.From.Viewed, k.To.Viewed = k.From.Use == "AVAILABLE", k.To.Use == "AVAILABLE"
	return nil
}

// validView 核看必须发生在当前经办代次、原单、原修订及本次实际身份下。
func (q *ResolutionApplication) validView(t *approvalTicket) bool {
	k, o, v := &q.Check, q.Operator, q.Route
	return q.Views != nil && v.Valid() && v.Tenant == k.Tenant && v.Book == k.Book && v.Case == t.record.ID && v.Revision == t.row.ID &&
		v.User == int64(o.Actor.UserID) && v.Binding == o.Binding && v.OwnerEpoch == t.owners.docket.OwnerEpoch
}
