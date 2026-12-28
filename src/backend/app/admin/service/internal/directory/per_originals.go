// 审批原件与实际审批共用当前修订、核准目录、原任务和办理人选择。
package directory

import (
	"context"
	"encoding/json"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// OriginalAccess 由当前登录人构造，每次授权都在调用方的已锁事务内重读。
type OriginalAccess struct {
	Workflow Workflow        // 登录及选账依据。
	Store    data.SecretRepo // 本企业的资料仓储。
}

// NameSourceStore 同名核对沿用同一资料仓储，不改写调用方选账和会话。
func (a OriginalAccess) NameSourceStore() data.SecretRepo {
	return a.Store
}

// CompleteOriginals 针对所有送审修订整批核对，禁止从另一账套补件。
func (a OriginalAccess) CompleteOriginals(ctx context.Context, tx *ent.Tx, q ApprovalRevisions) (map[int64]bool, error) {
	actor := a.Workflow.Editor.Actor
	if tx == nil || q.Tenant != int64(actor.TenantID) || q.Book != actor.BookID {
		return nil, ErrForbidden
	}
	if len(q.IDs) == 0 || a.Store.Keys == nil {
		return nil, nil
	}
	docs, err := tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.Kind("ENTRY"), d.RevisionIDIn(q.IDs...)).All(ctx)
	if err != nil {
		return nil, err
	}
	return a.Store.CompleteSets(ctx, tx, docs)
}

// RequireViewed 不新开事务或逆序取锁，只用同一笔审批中的逐件凭据。
func (a OriginalAccess) RequireViewed(ctx context.Context, tx *ent.Tx, r per.ViewRoute) error {
	return a.Repo().RequireViewed(ctx, tx, r)
}

// Repo 查阅和批准共用同一套实时权限与受控集合。
func (a OriginalAccess) Repo() data.ViewRepo {
	store := a.Store
	store.Session = a.Workflow.Editor.Actor
	return data.ViewRepo{Store: store, Revision: a.revision, Authorize: a.authorize, Pool: checkOriginalPool}
}

// revision 原单、修订、选账和经办代次必须同时吻合。
func (a OriginalAccess) revision(ctx context.Context, tx *ent.Tx, q per.ViewRequest) (per.OriginalSet, error) {
	r, actor := q.Route, a.Workflow.Editor.Actor
	if r.Purpose != "APPROVAL" || r.Tenant != int64(actor.TenantID) || r.Book != actor.BookID || r.User != int64(actor.UserID) {
		return per.OriginalSet{}, ErrForbidden
	}
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(r.Tenant), d.BookID(r.Book), d.CaseID(r.Case), d.RevisionID(r.Revision), d.OwnerEpoch(r.OwnerEpoch)).Only(ctx)
	if err != nil {
		return per.OriginalSet{}, ErrForbidden
	}
	return approvalOriginalSet(ctx, tx, doc)
}

// approvalOriginalSet 路由预检和传输时的锁内复验共用同一修订的原件范围。
func approvalOriginalSet(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket) (per.OriginalSet, error) {
	// 送审时已冻结证明密文号，不能由请求选择同稿的其他材料。
	if doc.Kind == "IDENTITY" {
		return profileOriginals(ctx, tx, doc)
	}
	return data.DocketOriginals(doc)
}

// materialSession 只读已锁的企业版本和数据库时钟，重核当前选择、账号、成员、绑定与权限。
func (a OriginalAccess) materialSession(ctx context.Context, tx *ent.Tx) (*workSession, error) {
	w := a.Workflow
	actor := w.Editor.Actor
	if !w.User.ContextCurrent() || !actor.SelectionEnabled || actor.Choice == nil {
		return nil, ErrForbidden
	}
	ctx = viewer.NewSystemViewerContext(ctx)
	snapshot, err := materialSnapshot(ctx, tx, int64(actor.TenantID))
	if err != nil {
		return nil, err
	}
	// 复用实际审批组池所用的材料服务，只查齐备，不在组池中签发回执。
	w.ApprovalViews = a
	x := &workSession{subject: w.User, ctx: ctx, Editor: roles.Editor{Tx: tx, Actor: actor, AccountSnapshot: snapshot}}
	if err = x.begin(w, false); err != nil || x.me == nil {
		return nil, ErrForbidden
	}
	return x, nil
}

// materialTicket 只认当前登记和当前修订的真实门店。
func (a OriginalAccess) materialTicket(ctx context.Context, tx *ent.Tx, id int64) (*approvalTicket, error) {
	x, err := a.materialSession(ctx, tx)
	if err != nil {
		return nil, err
	}
	all, err := x.approvalTickets(id)
	if err != nil || len(all) != 1 {
		return nil, ErrForbidden
	}
	t := all[0]
	if !t.originalSource() {
		return nil, ErrForbidden
	}
	return t, nil
}

// ApprovalRoute 只从当前登录人的待办任务和不关闭的池行重建核看定位。
// 页面只提交单号、件号和版次，任务、步骤、代次和池行都由服务端决定。
func (a OriginalAccess) ApprovalRoute(ctx context.Context, id, asset, edition int64) (per.ViewRoute, error) {
	var out per.ViewRoute
	err := a.Workflow.runPERScope(ctx, &data.PERApprovalScope{Case: id}, false, func(x *workSession) error {
		route, err := x.approvalViewRoute(id, asset, edition)
		out = route
		return err
	})
	if err != nil {
		return per.ViewRoute{}, err
	}
	return out, nil
}

// approvalViewRoute 核看只认本店入职单和当前登录人的未关闭池行。
func (x *workSession) approvalViewRoute(id, asset, edition int64) (per.ViewRoute, error) {
	rows, err := x.approvalTickets(id)
	if err != nil || len(rows) != 1 {
		return per.ViewRoute{}, ErrForbidden
	}
	t := rows[0]
	route, err := t.approvalOriginalRoute()
	if err != nil {
		return per.ViewRoute{}, err
	}
	// 不属于本修订审批证件清单的原件统一拒绝，仓储仍锁内重验整套。
	set, err := approvalOriginalSet(x.ctx, x.Tx, t.pool.docket)
	if err != nil {
		return per.ViewRoute{}, err
	}
	for _, f := range set.Files {
		if f.ID == asset && f.Edition == edition {
			return route, nil
		}
	}
	return per.ViewRoute{}, ErrForbidden
}

// approvalOriginalRoute 原件清单与单件查看共用当前修订和开放池定位。
func (t *approvalTicket) approvalOriginalRoute() (per.ViewRoute, error) {
	// 冻结规则先于池定位解析，当前任务和本人候选来源都由锁内重建。
	if t.selectRule() != nil || t.pool == nil || t.pool.task == nil || t.pool.chosen == nil || t.me == nil || !t.originalSource() {
		return per.ViewRoute{}, ErrForbidden
	}
	return t.originalRoute(), nil
}

// originalRoute 取件、展示及批准使用完全相同的任务与授权代次。
func (t *approvalTicket) originalRoute() per.ViewRoute {
	doc, task, s := t.pool.docket, t.pool.task, t.pool.chosen
	return per.ViewRoute{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, User: int64(t.Actor.UserID), Binding: t.me.BindingID,
		Case: doc.CaseID, Revision: doc.RevisionID, OwnerEpoch: doc.OwnerEpoch, Task: task.ID, Step: task.StepNo, Generation: task.Generation,
		Pool: s.ID, Purpose: "APPROVAL"}
}

// authorize 同一节点必须被审批规则和原件矩阵同时选中，禁止把新资格拼到旧来源。
func (a OriginalAccess) authorize(ctx context.Context, tx *ent.Tx, r per.ViewRoute, _ per.OriginalSet) (per.ViewGrant, error) {
	t, err := a.materialTicket(ctx, tx, r.Case)
	if err != nil || t.selectRule() != nil || !t.canAct("APPROVE") {
		return per.ViewGrant{}, ErrForbidden
	}
	// 证明每次读取与登记都要复验全部在职范围、原件资格和自然人回避。
	if t.attachedProfile() {
		if _, err = t.approverGrant(t.body.Profile); err != nil {
			return per.ViewGrant{}, err
		}
	}
	// 再比对整个核看定位，不接受已替换的任务或来源。
	if t.pool.task == nil || t.pool.chosen == nil || t.pool.task.State != "OPEN" || t.row.ID != r.Revision || t.originalRoute() != r {
		return per.ViewGrant{}, ErrForbidden
	}
	s := t.pool.chosen
	grant := per.ViewGrant{Route: r, Member: int64(t.me.MembershipID), Source: s.Key, Allowed: true, Qualification: t.Guard,
		Scope: orgDigest(s.ViewSet, s.Version, t.team.Catalog.Version, t.Actor.Epoch)}
	t.originalTerm(&grant)
	return grant, nil
}

// originalTerm 真实委托和双方授权中最早的到期时刻限制本次传送。
func (t *approvalTicket) originalTerm(g *per.ViewGrant) {
	s, n := t.pool.chosen, t.fixed.rule.Nodes[t.Value.Step-1]
	if d := s.Candidate.Delegation; d != nil {
		a := s.Candidate.Principal
		g.Delegated, g.Principal, g.PrincipalBinding, g.PrincipalQualification = true, int64(a.MemberID), a.BindingID, t.Guard
		g.Until = d.End
		boundGrant(g, t.poolGrants(t.team.Members[a.MemberID], n)[0].Until)
	}
	for _, row := range t.poolGrants(t.me, n) {
		if g.Delegated || poolSourceKey(row) == s.Key {
			boundGrant(g, row.Until)
			return
		}
	}
	g.Allowed = false
}

// boundGrant 截止为零表示来源没有单独的时限。
func boundGrant(g *per.ViewGrant, end time.Time) {
	if !end.IsZero() && (g.Until.IsZero() || end.Before(g.Until)) {
		g.Until = end
	}
}

// checkOriginalPool 再核原行存续，不能用曾经属于此人的旧池行签发记录。
func checkOriginalPool(ctx context.Context, tx *ent.Tx, grant per.ViewGrant) error {
	r := grant.Route
	ok, err := tx.HcmPerTaskPool.Query().Where(p.TenantID(r.Tenant), p.BookID(r.Book), p.TaskID(r.Task), p.Generation(r.Generation), p.ID(r.Pool),
		p.BindingID(r.Binding), p.MemberID(grant.Member), p.SourceKey(grant.Source), p.ClosedAtIsNil()).Exist(ctx)
	if err != nil || !ok {
		return ErrForbidden
	}
	return nil
}

// materialSnapshot 统一取锁后只读一次，不再次申请账号或企业锁。
func materialSnapshot(ctx context.Context, tx *ent.Tx, tenant int64) (roles.AccountSnapshot, error) {
	var rows []struct {
		Version int64     // 撤回再授权也不会回退到原版本。
		Stamp   time.Time // 锁内的真实时刻。
	}
	err := tx.HcmTenantGuard.Query().Where(g.ID(tenant)).Select(g.FieldVersion).
		Modify(func(s *sql.Selector) { s.AppendSelectAs("clock_timestamp()", "stamp") }).Scan(ctx, &rows)
	if err != nil || len(rows) != 1 || rows[0].Stamp.IsZero() {
		return roles.AccountSnapshot{}, ErrForbidden
	}
	return roles.AccountSnapshot{Now: rows[0].Stamp, Guard: rows[0].Version}, nil
}

// attachedProfile 只有正式归单的资料更正才有可核看的证明。
func (t *approvalTicket) attachedProfile() bool {
	return t.body.Profile != nil && t.body.Profile.Attached
}

// originalSource 仅限当前门店、原单和办理修订一致的入职或资料证明。
func (t *approvalTicket) originalSource() bool {
	return t.pool != nil && (t.sourceKind() == "ENTRY" || t.attachedProfile()) &&
		t.entryStore(t.body.Object) == t.body.Store && t.matchesDocket(t.pool.docket)
}

// profileOriginals 以同一修订中的密文号定位归单证明。
func profileOriginals(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket) (per.OriginalSet, error) {
	rev, err := tx.HcmRevision.Get(ctx, doc.RevisionID)
	if err != nil {
		return per.OriginalSet{}, err
	}
	row, err := tx.HcmCase.Get(ctx, doc.CaseID)
	if err != nil {
		return per.OriginalSet{}, err
	}
	var body approvalPayload
	// 只接受当前人员同一更正稿冻结的原件。
	if !docketRevisionMatches(doc, row, rev) || json.Unmarshal(rev.Payload, &body) != nil || body.Profile == nil || !body.Profile.Attached || doc.PersonID == nil || *doc.PersonID != body.Profile.Person {
		return per.OriginalSet{}, ErrForbidden
	}
	return data.ProfileProofSet(doc, body.Profile.Proof)
}
