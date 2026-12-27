// 同名核查沿用原单的经办、历史回避、现有候选来源和公共核看接口。
package directory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NameReview 使用服务端重建的完整组及当前授权，不能从页面接收核看结论。
type NameReview struct {
	Operator data.EntryOperator // 核对人的当前身份
	Source   data.ReviewSource  // 核定来源
	Command  data.NameCommand   // 同一核对任务和意见
	Views    ApprovalViews      // 公共原件核看
}

// Record 将公共锁、实办来源、原件和候选证据串在同一命令中。
func (q NameReview) Record(ctx context.Context, tx *ent.Tx) error {
	s, o := q.Command.Set, q.Operator
	if q.Views == nil || q.Command.ProofFor == nil || s.Tenant != int64(o.Actor.TenantID) || s.Book != o.Actor.BookID || !q.Command.At.Equal(o.At) {
		return roles.ErrForbidden
	}
	roots := make([]int64, 0, len(s.Rows))
	for _, row := range s.Rows {
		roots = append(roots, row.Root)
	}
	if err := o.Lock(ctx, tx, s.Revision, roots); err != nil {
		return err
	}
	x := &workSession{ctx: ctx, Editor: roles.Editor{Tx: tx, Actor: o.Actor}}
	t, err := x.reviewParties(s.Revision)
	if err != nil {
		return err
	}
	if err = q.current(t); err != nil {
		return err
	}
	return q.record(t)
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

// current 锁内重查原单组代、当前经办与历任回避，实际与委托人分别核对。
func (q NameReview) current(t *approvalTicket) error {
	s, o, g := q.Command.Set, q.Operator, q.Command.Check.Grant
	d := t.owners.docket
	handler, ok := t.currentHandler()
	if !ok || handler.BindingID != s.Binding || d.MatchEpoch != s.Epoch || d.SubjectKey != s.Subject {
		return roles.ErrConflict
	}
	if g.Member != int64(o.Actor.MembershipID) || g.Binding != o.Binding || g.Actor != o.Person || g.Authority != q.Source.Key {
		return roles.ErrForbidden
	}
	if t.owners.excluded(g.Actor, t.aliases) || g.Principal != "" && t.owners.excluded(g.Principal, t.aliases) {
		return roles.ErrForbidden
	}
	return q.candidates(t)
}

// candidates 一次重查原档和根版本，拒绝冻结后换人或归并。
func (q NameReview) candidates(t *approvalTicket) error {
	s := q.Command.Set
	ids := make([]int64, 0, len(s.Rows)*2)
	for _, v := range s.Rows {
		ids = append(ids, v.ID, v.Root)
	}
	rows, err := t.Tx.HcmPerPerson.Query().Where(p.TenantID(s.Tenant), p.IDIn(ids...)).Select(p.FieldID, p.FieldPersonKey, p.FieldVersion, p.FieldCanonicalID, p.FieldState).All(t.ctx)
	if err != nil {
		return err
	}
	byID := map[int64]*ent.HcmPerPerson{}
	for _, item := range rows {
		byID[item.ID] = item
	}
	for _, v := range s.Rows {
		item, root := byID[v.ID], byID[v.Root]
		if item == nil || root == nil || item.Version != v.Version || item.PersonKey != v.Person || root.PersonKey != v.Owner || root.Version != v.RootVersion || root.State != "ACTIVE" || root.CanonicalID != nil {
			return roles.ErrConflict
		}
		if v.Root != v.ID && (item.State != "MERGED" || valueOf(item.CanonicalID) != v.Root) {
			return roles.ErrConflict
		}
	}
	return nil
}

// record 核看只认可本次来源。未收或已清的候选仍由原件方验证新证与替代证据。
func (q NameReview) record(t *approvalTicket) error {
	v := q.Command
	g, d := v.Check.Grant, t.owners.docket
	k := data.ReviewClaim{ID: v.Review, Book: d.BookID, Expected: v.Expected, Generation: v.Generation, Basis: v.Set.Basis, Proof: v.Check.Proof,
		Member: g.Member, Binding: g.Binding, Actor: g.Actor, Principal: g.Principal}
	if err := q.Source.Require(t.ctx, t.Tx, d.TenantID, k); err != nil {
		return err
	}
	route := per.ViewRoute{Tenant: d.TenantID, Book: d.BookID, User: int64(t.Actor.UserID), Binding: g.Binding, Case: d.CaseID, Revision: d.RevisionID,
		OwnerEpoch: d.OwnerEpoch, Review: v.Review, Pool: q.Source.Pool, Generation: v.Generation, Purpose: "NAME"}
	if !route.Valid() {
		return roles.ErrForbidden
	}
	if err := q.Views.RequireViewed(t.ctx, t.Tx, route); err != nil {
		return err
	}
	v.Check.Viewed = true
	// 空映射与未填映射同义，不能改写冻结摘要的原始表示。
	if !q.aliasesCurrent(t) {
		return roles.ErrConflict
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
