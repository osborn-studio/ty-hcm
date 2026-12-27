// 把新登记的人事原单接回平台审批，旧受理既有指派不升级为池。
package directory

import (
	"cmp"
	"fmt"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/flowroute"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// personnelTaskPool 在同一事务中读取和比较可竞争来源。按节点保存首代与重查的完整来源。
type personnelTaskPool struct {
	poolDocuments                                 // 当前两级资料范围及审批原件。
	excluded      map[string]bool                 // 员工、经办和提出人含历史绑定及其代理双方。
	replay        *ent.HcmTask                    // 已受理回查定位到原步骤，不按同一代号猜测。
	docket        *ent.HcmPerDocket               // 原单的当前修订和员工。
	plan          *flow.PersonnelPool             // 交由平台 Decide 的同一组事实。
	routes        [][]poolAssignment              // 按冻结步号排列的候选来源。
	stored        map[int64][]*ent.HcmPerTaskPool // 原修订内各代已派发的全部来源。
	task          *ent.HcmTask                    // 当前锁定的单步任务。
	current       flow.Resolution                 // 由真实步骤得到的核验范围。
	chosen        *poolAssignment                 // 本人待办内固定到一条仍有资格的来源。
	live          bool                            // 原池还有人能办。
	fresh         bool                            // 按原规则可派新代。
}

// poolAssignment 保留一条可独立重查的授权，按池行唯一标识。
type poolAssignment struct {
	flow.PoolSource            // 实际及应办双方和不可替换的来源。
	Basis           string     // 绑定资格、授权证明和当前规则的摘要。
	Pair            *[2]string `json:",omitempty"` // 委托实际使用的受托人和委托人授权号。
	ID              int64      // 本次选定的真实池行，初派前为零。
	Version         int64      // 原行条件更新版本。
}

// attachPools 先按账套批量查登记，再依当前修订分派，办公列表不逐行访问数据库。
func (x *workSession) attachPools(all []*approvalTicket) error {
	var rows []*ent.HcmPerDocket
	tickets := make(map[int64]*approvalTicket, len(all))
	// 沿用接手流程已经还原的原单登记，避免两套当前经办判断。
	for _, t := range all {
		if t.owners == nil {
			continue
		}
		if err := t.bindPool(t.owners.docket); err != nil {
			return err
		}
		if t.pool != nil {
			rows = append(rows, t.pool.docket)
			tickets[t.record.ID] = t
		}
	}
	return x.loadPoolRows(all, rows, tickets)
}

// loadPoolRows 收齐历任名单和必看件后，才能据实时资格解析已登记的任务。
func (x *workSession) loadPoolRows(all []*approvalTicket, rows []*ent.HcmPerDocket, tickets map[int64]*approvalTicket) error {
	if len(rows) > 0 {
		if err := x.poolHistory(rows, tickets); err != nil {
			return err
		}
		if err := x.poolMaterials(all); err != nil {
			return err
		}
	}
	return x.attachPoolRows(all)
}

// bindPool 登记修订、公司与经办人必须真实对应当前原单，不能回落旧路径。
func (t *approvalTicket) bindPool(row *ent.HcmPerDocket) error {
	// 已受理的非池化任务只走原流程。
	if len(t.tasks) > 0 && !t.tasks[0].PoolMode {
		return nil
	}
	// 批准后接手保留原受理人，当前办理人只认 0016 按历史还原的身份。
	owner, ok := t.currentHandler()
	if !ok || row.CaseID != t.record.ID || row.RevisionID != t.row.ID || row.CompanyKey != t.record.CompanyKey || row.SubjectKey == "" ||
		row.OwnerBindingID != owner.BindingID || row.OwnerMember != int64(owner.MemberID) || owner.PersonKey == "" || !t.owners.people[row.SubjectKey] {
		return ErrConflict
	}
	t.pool = &personnelTaskPool{docket: row, stored: map[int64][]*ent.HcmPerTaskPool{}}
	return nil
}

// preparePool 取冻结规则的全部节点，不从请求中读取候选人或角色。
func (t *approvalTicket) preparePool() error {
	p := t.pool
	base := flow.Resolution{TenantID: t.Actor.TenantID, BookID: t.Actor.BookID, BusinessCode: "PER", ScopeKey: t.body.Object,
		OwnerKey: t.Value.Owner.PersonKey, SubmitterKey: t.Value.Submitter.PersonKey, At: t.Now}
	if t.Value.State == "DRAFT" {
		base.SubmitterKey = base.OwnerKey
	}
	// 按稳定顺序构造服务器预览凭据。
	nodes := t.fixed.rule.Nodes
	p.plan = base.NewPersonnelPool(p.docket.SubjectKey, nodes, t.sourceKind(), len(nodes) == 2)
	if t.crossStore() {
		p.plan.ReceiptStore(t.body.Term.Target.Object)
	}
	if err := t.currentPool(); err != nil {
		return err
	}
	return t.poolRoutes(base)
}

// poolRoutes 只遍历本修订冻结的节点，不再重新选择规则。
func (t *approvalTicket) poolRoutes(base flow.Resolution) error {
	p := t.pool
	for i, n := range t.fixed.rule.Nodes {
		base.NodeCode = n.Code
		route, err := t.poolRoute(base, n)
		if err != nil {
			return err
		}
		rows := t.poolAssignments(int32(i+1), route, n)
		p.routes = append(p.routes, rows)
	}
	return p.availability()
}

// poolRoute 保留同一节点的全部候选，组织单人流程仍自行解析唯一人。
func (t *approvalTicket) poolRoute(base flow.Resolution, n flow.Node) (flow.Resolution, error) {
	in := t.nodeRoute(base, n)
	// 按有效成员和角色解析规则。
	for _, m := range t.team.Members {
		in.Members = append(in.Members, flowroute.Member{Actor: workActor(m), RoleIDs: m.Roles, Allowed: t.permit(m, n.Action, n.Code, "PENDING")})
	}
	r, err := flowroute.Build(in)
	if err != nil {
		return r, err
	}
	// 别名回避只过滤不更改真实身份，不使用唯一候选的结果。
	aliases, err := t.routeAliases()
	if err != nil {
		return r, err
	}
	return per.IndependentCandidates(r, aliases)
}

// poolAssignments 排序保证同一组候选的预览签名不随映射枚举次序改变。
func (t *approvalTicket) poolAssignments(step int32, r flow.Resolution, n flow.Node) []poolAssignment {
	var rows []poolAssignment
	// 每份授权均保留自身编号和范围。
	for _, c := range r.Candidates {
		if t.pool.excluded[c.Assignee.PersonKey] || t.pool.excluded[c.Principal.PersonKey] {
			continue
		}
		for _, pair := range t.grantPairs(n, c) {
			s := t.poolSource(n, c, pair)
			if t.pool.include(step, &s) {
				rows = append(rows, s)
			}
		}
	}
	slices.SortFunc(rows, orderPoolAssignments)
	t.selectSource(step, rows)
	return rows
}

// orderPoolAssignments 同人多授权仍按来源分行。
func orderPoolAssignments(a, b poolAssignment) int {
	if v := cmp.Compare(a.Candidate.Assignee.MemberID, b.Candidate.Assignee.MemberID); v != 0 {
		return v
	}
	return cmp.Compare(a.Key, b.Key)
}

// poolSourceKey 直授权和角色版本不可互换。
func poolSourceKey(r scopeproof.Row) string {
	if r.DirectID > 0 {
		return fmt.Sprintf("direct:%d", r.DirectID)
	}
	return fmt.Sprintf("grant:%d", r.GrantID)
}

// poolGrants 限本成员、当前账套和确切对象上完整覆盖本步的来源。
func (t *approvalTicket) poolGrants(m *scopeproof.Colleague, n flow.Node) []scopeproof.Row {
	q := t.approvalRequest(m, n.Action, n.Code, "PENDING")
	if !t.exitSidePermit(m, q) {
		return nil
	}
	store := t.body.Store
	if n.Action == "receive" && t.crossStore() {
		q.Objects, store = []string{t.body.Term.Target.Object}, t.body.Term.Target.Store
	}
	return t.poolSourcesFor(m, q, store)
}

// poolSourcesFor 在各侧资格齐备后，选择实际签署的主授权。
func (t *approvalTicket) poolSourcesFor(m *scopeproof.Colleague, q policy.Request, store string) []scopeproof.Row {
	items := personnelItems(t.team.Catalog)
	var grants []scopeproof.Row
	// 先逐条核对身份范围和目录叶子，再复验授权用途。
	for _, row := range m.Rows {
		it, ok := items[row.ItemID]
		if !ok || it.Action != q.Action || row.ObjectID != q.Objects[0] || row.Key != store || row.Group != "" || !matchesRosterLeaf(it, row) {
			continue
		}
		p, err := scopecatalog.NormalizeProfile(it.Profile)
		if err == nil && p.Node == q.Node && approvalAllowed(q, p, row) {
			grants = append(grants, row)
		}
	}
	return grants
}

// poolMove 复用原审批的版本推进和信号，不使用组织的单人解析。
func (t *approvalTicket) poolMove(c flow.Decision) (per.ApprovalMove, error) {
	if t.pool.plan == nil {
		if err := t.preparePool(); err != nil {
			return per.ApprovalMove{}, err
		}
	}
	c.Pool, c.Route, c.Exceptional = t.pool.plan, t.pool.current, c.Action == "EXCEPTION_RETURN"
	if err := t.approvalViewed(c.Action); err != nil {
		return per.ApprovalMove{}, err
	}
	// 同一张原单的预览绑定规则、修订、登记版与实际来源。
	move, err := per.MoveApproval(t.Value, c, valueOf(t.seat.Reserve))
	// 经办人有送审资格但候选缺必看资料，返回配置冲突。
	if c.Action == "SUBMIT" && (err == flow.ErrForbidden || err == flow.ErrNoApprover) {
		return per.ApprovalMove{}, ErrConflict
	}
	if err != nil {
		return per.ApprovalMove{}, err
	}
	t.proof = orgDigest(t.Guard, t.record.Version, t.row.ID, t.Value, c.Actor, c.Action, c.Reason, move.Next, t.fixed.row.ID, t.fixed.rule,
		t.pool.docket.Version, t.pool.routes, t.pool.chosen)
	return move, nil
}
