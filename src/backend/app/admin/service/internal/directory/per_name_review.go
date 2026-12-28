// 同名核查沿用原单的经办、历史回避、现有候选来源和公共核看接口。
package directory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NameReview 使用服务端重建的完整组及当前授权，不能从页面接收核看结论。
type NameReview struct {
	Query    data.CandidateQuery `json:"-"` // 受控标记和核定姓名
	Operator data.EntryOperator  // 核对人的当前身份
	Source   data.ReviewSource   // 核定来源
	Command  data.NameCommand    // 同一核对任务和意见
	Views    ApprovalViews       // 公共原件核看
}

// Record 将公共锁、实办来源、原件和候选证据串在同一命令中。
func (q NameReview) Record(ctx context.Context, tx *ent.Tx) error {
	if q.Views == nil || q.Command.ProofFor == nil {
		return roles.ErrForbidden
	}
	t, err := q.lock(ctx, tx)
	if err != nil {
		return err
	}
	// 旧组的核看凭证不能用于人员或工作已经发生变化的新组。
	changed, err := q.changed(t)
	if err != nil {
		return err
	}
	if changed {
		return roles.ErrConflict
	}
	return q.record(t)
}

// lock 只有领取任务、看原件和提交意见要求当前个人来源仍开放。
func (q NameReview) lock(ctx context.Context, tx *ent.Tx) (*approvalTicket, error) {
	t, err := q.lockGroup(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err = q.current(t); err != nil {
		return nil, err
	}
	return t, q.Source.Require(ctx, tx, q.Command.Set.Tenant, q.claim())
}

// lockGroup 系统失效和个人核查都按相同顺序核实原单和整组身份。
func (q NameReview) lockGroup(ctx context.Context, tx *ent.Tx) (*approvalTicket, error) {
	s, o := q.Command.Set, q.Operator
	if s.Tenant != int64(o.Actor.TenantID) || s.Book != o.Actor.BookID || !q.Command.At.Equal(o.At) || s.Tenant != q.Query.Tenant {
		return nil, roles.ErrForbidden
	}
	// 候选人可能来自多个账套，所有根必须一次取锁。
	if err := o.Lock(ctx, tx, s.Revision, nameRoots(s)); err != nil {
		return nil, err
	}
	x := &workSession{ctx: ctx, Editor: roles.Editor{Tx: tx, Actor: o.Actor}}
	return x.reviewParties(s.Revision)
}

// currentGroup 读取原件时已经持有公共锁，也必须复核该组当时的办理人、本人及组代。
func (q NameReview) currentGroup(t *approvalTicket) error {
	s, d := q.Command.Set, t.owners.docket
	if d == nil || d.MatchEpoch != s.Epoch || d.SubjectKey != s.Subject || d.BasisDigest != s.Basis {
		return roles.ErrConflict
	}
	handler, ok := t.currentHandler()
	if !ok || handler.BindingID != s.Binding {
		return roles.ErrConflict
	}
	return nil
}

// nameRoots 依核查全集而非个人可见范围取得锁定对象。
func nameRoots(s perstore.CandidateSet) []int64 {
	roots := make([]int64, 0, len(s.Rows))
	for _, row := range s.Rows {
		roots = append(roots, row.Root)
	}
	return roots
}

// reviewParties 复用公共办理记录，接手后不再用修订初始经办人代表当前经办人。
func (x *workSession) reviewParties(revision int64) (*approvalTicket, error) {
	tenant, book := int64(x.Actor.TenantID), x.Actor.BookID
	row, err := x.Tx.HcmRevision.Query().Where(r.ID(revision), r.TenantID(tenant), r.BookID(book)).Only(x.ctx)
	if err != nil {
		return nil, err
	}
	root, err := x.Tx.HcmCase.Query().Where(c.ID(row.CaseID), c.TenantID(tenant), c.BookID(book), c.BusinessCode("PER"), c.CurrentNo(row.RevisionNo)).Only(x.ctx)
	if err != nil {
		return nil, err
	}
	return x.reviewOwners(row, root)
}

// reviewOwners 整条原单的关联经办和已核别名共同决定回避范围。
func (x *workSession) reviewOwners(row *ent.HcmRevision, root *ent.HcmCase) (*approvalTicket, error) {
	owners, err := x.caseOwners(map[int64]*ent.HcmCase{root.ID: root})
	if err != nil {
		return nil, err
	}
	if owners[root.ID] == nil {
		return nil, roles.ErrConflict
	}
	aliases, err := x.approvalAliases()
	if err != nil {
		return nil, err
	}
	return &approvalTicket{ticket: &ticket{workSession: x, row: row, record: root}, owners: owners[root.ID], aliases: aliases}, nil
}

// current 核实本人和委托人的实际资格与历任回避。
func (q NameReview) current(t *approvalTicket) error {
	if err := q.currentGroup(t); err != nil {
		return err
	}
	o, g := q.Operator, q.Command.Check.Grant
	if g.Member != int64(o.Actor.MembershipID) || g.Binding != o.Binding || g.Actor != o.Person || g.Authority != q.Source.Key {
		return roles.ErrForbidden
	}
	if t.owners.excluded(g.Actor, t.aliases) || g.Principal != "" && t.owners.excluded(g.Principal, t.aliases) {
		return roles.ErrForbidden
	}
	return nil
}

// changed 按姓名和可信标记重算全集，新增、归并、删失或标记变化会使整组失效。
func (q NameReview) changed(t *approvalTicket) (bool, error) {
	rows, err := data.LockCandidates(t.ctx, t.Tx, q.Query)
	if err != nil {
		return false, err
	}
	old := q.Command.Set.Rows
	if len(rows) != len(old) || !q.aliasesCurrent(t) {
		return true, nil
	}
	// 按原档号对应历史候选，不能以总数未变代替逐人复核。
	byID := make(map[int64]perstore.Candidate, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	for _, v := range old {
		item := byID[v.ID]
		if item.Version != v.Version || item.Person != v.Person || item.Root != v.Root || item.Owner != v.Owner || item.RootVersion != v.RootVersion || item.Strong != v.Strong {
			return true, nil
		}
	}
	return false, nil
}

// claim 单一来源身份来自已核权限，不能另选同池获权人。
func (q NameReview) claim() data.ReviewClaim {
	v := q.Command
	g := v.Check.Grant
	return data.ReviewClaim{ID: v.Review, Book: v.Set.Book, Expected: v.Expected, Generation: v.Generation, Basis: v.Set.Basis,
		Proof: v.Check.Proof, Member: g.Member, Binding: g.Binding, Actor: g.Actor, Principal: g.Principal}
}

// record 核看只认可本次来源。未收或已清的候选仍由原件方验证新证与替代证据。
func (q NameReview) record(t *approvalTicket) error {
	v := q.Command
	g, d := v.Check.Grant, t.owners.docket
	k := q.claim()
	route := per.ViewRoute{Tenant: d.TenantID, Book: d.BookID, User: int64(t.Actor.UserID), Binding: g.Binding, Case: d.CaseID, Revision: d.RevisionID,
		OwnerEpoch: d.OwnerEpoch, Review: v.Review, Pool: q.Source.Pool, Generation: v.Generation, Purpose: "NAME"}
	if !route.Valid() {
		return roles.ErrForbidden
	}
	// 只有公共核看记录与本代办理来源吻合才允许记下意见。
	if v.Check.Verdict == "SUPPLEMENT" {
		v.Check.Viewed, v.Check.NewID = false, false
	} else {
		if err := q.Views.RequireViewed(t.ctx, t.Tx, route); err != nil {
			return err
		}
		v.Check.Viewed = true
	}
	if err := data.RecordName(t.ctx, t.Tx, v); err != nil {
		return err
	}
	return k.CloseReviewPool(t.ctx, t.Tx, d.TenantID, v.At)
}

// aliasesCurrent 只比对本组涉及的身份；无关人员归并不影响当前组摘要。
func (q NameReview) aliasesCurrent(t *approvalTicket) bool {
	s, g := q.Command.Set, q.Command.Check.Grant
	keys := append([]string{s.Subject, g.Actor, g.Principal}, s.Handlers...)
	keys = append(keys, s.Roster...)
	for _, row := range s.Rows {
		keys = append(keys, row.Person, row.Owner)
	}
	for _, key := range keys {
		if s.Aliases[key] != t.aliases[key] {
			return false
		}
	}
	return true
}
