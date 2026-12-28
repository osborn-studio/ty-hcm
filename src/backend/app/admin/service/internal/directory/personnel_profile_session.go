// 共用资料事务复用平台账号锁、当前团队和原单审批，不开放独立提交通道。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// ProfileTarget 指定本次办理的人员和可选原单，企业账套只取当前会话。
type ProfileTarget struct {
	Person   int64 // 已核人员根
	Revision int64 // 审批修订，直改和首次申请为零
}

// profileGrantQuery 一次权限核验所需的成员、动作、字段和真实工作。
type profileGrantQuery struct {
	actor   string            // 当前成员自然人键
	member  int64             // 当前成员编号
	binding int64             // 当前绑定编号
	action  string            // 本次动作
	subject string            // 被办理员工自然人键
	works   []ProfileWork     // 全部受影响工作
	fields  map[string]string // 字段及用途
	read    bool              // 只读查询逐项核权
}

// catalogGrant 将归一化目录配置和实际授权行配对核验。
type catalogGrant struct {
	profile scopecatalog.Profile // 已归一化流程和字段条件
	row     scopeproof.Row       // 原始授权行
}

// ProfileSession 仅在同一个真实事务内暴露资料办理所需能力。
type ProfileSession struct {
	x         *workSession
	cardMaker string // 核卡提交人，独立核对时排除。
}

// ProfileWork 一份实际在职工作及其授权对象。
type ProfileWork struct {
	Use    data.ProfileUse // 真实工作及使用截止
	Object string          // 组织稳定标识
	Store  string          // 主店稳定键
}

// Profile 以统一命令事务处理资料，读取只取共享锁。
func (s SelfAccess) Profile(ctx context.Context, target ProfileTarget, command bool, fn func(*ProfileSession) error) error {
	work := commandWork{op: roles.AccountOperation{Write: command}}
	if command {
		work.cmd = &perstore.Command{}
	}
	work.op.Related = profileAccounts(s, target)
	work.op.Run = func(c context.Context, tx *ent.Tx, snapshot roles.AccountSnapshot) error {
		x := &workSession{ctx: c, subject: s.User, command: work.cmd, Editor: roles.Editor{Tx: tx, Actor: s.personnelActor(), AccountSnapshot: snapshot}}
		if err := x.loadProfileTeam(s); err != nil {
			return err
		}
		return fn(&ProfileSession{x: x})
	}
	return work.execute(ctx, s, s.personnelActor())
}

// loadProfileTeam 只核业务身份和范围，不把管理资格当作资料办理权限。
func (x *workSession) loadProfileTeam(s SelfAccess) error {
	if err := identity.RecheckBook(x.ctx, x.Tx.Client(), s.User); err != nil {
		return ErrForbidden
	}
	a := x.Actor
	k := scopeproof.Key{TenantID: a.TenantID, BookID: a.BookID, MembershipID: a.MembershipID, UserID: a.UserID, Epoch: a.Epoch, Choice: a.Choice, At: x.Now}
	team, err := scopeproof.TeamAt(x.ctx, x.Tx.Client(), k)
	if err != nil {
		return err
	}
	x.team, x.me = team, team.Members[a.MembershipID]
	if x.me == nil {
		return ErrForbidden
	}
	return nil
}

// profileAccounts 首次取锁即收集原单与人员的全部账号，禁止后续逆序补锁。
func profileAccounts(s SelfAccess, target ProfileTarget) func(context.Context, *ent.Tx) ([]uint32, error) {
	return func(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
		binding, err := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(s.User.UserID)), hcmpersonbinding.EndedAtIsNil()).Only(ctx)
		if err != nil {
			return nil, err
		}
		o := data.EntryOperator{Actor: s.personnelActor(), Binding: binding.ID, Person: binding.PersonKey}
		query := data.EntryAccountQuery{Operator: o, Revision: target.Revision, Roots: []int64{target.Person}}
		return data.RelatedEntryAccounts(ctx, tx, query)
	}
}

// Context 返回当前事务上下文，不能跨请求保存。
func (p *ProfileSession) Context() context.Context { return p.x.ctx }

// Tx 返回当前真实事务，调用方不得另行提交。
func (p *ProfileSession) Tx() *ent.Tx { return p.x.Tx }

// Operator 返回锁内实际登录人与绑定，不从请求接收身份。
func (p *ProfileSession) Operator() data.EntryOperator {
	return data.EntryOperator{Actor: p.x.Actor, Binding: p.x.me.BindingID, Person: p.x.me.Person, At: p.x.Now}
}

// Person 核对当前企业和人员根，不返回其他人员资料。
func (p *ProfileSession) Person(id int64) (*ent.HcmPerPerson, error) {
	return p.x.Tx.HcmPerPerson.Get(p.x.ctx, id)
}

// Aliases 返回当前企业已核准的归并别名。
func (p *ProfileSession) Aliases() (map[string]string, error) {
	return p.x.approvalAliases()
}

// Now 返回锁内数据库时刻。
func (p *ProfileSession) Now() time.Time { return p.x.Now }

// Works 批量读取全部在职工作和主店，不在循环中逐份工作查库。
func (p *ProfileSession) Works(person int64, at time.Time) ([]ProfileWork, error) {
	uses, err := data.LockProfileWorks(p.x.ctx, p.x.Tx, data.ProfileWorkQuery{Tenant: int64(p.x.Actor.TenantID), Person: person, At: at})
	if err != nil {
		return nil, err
	}
	segments, err := p.mainSegments(uses, at)
	if err != nil {
		return nil, err
	}
	// 每份工作只回填其有效主店，不用请求指定门店。
	out := make([]ProfileWork, 0, len(uses))
	for _, use := range uses {
		segment := segments[use.Work]
		store := fmt.Sprint(segment.OrgID)
		out = append(out, ProfileWork{Use: use, Object: p.profileObject(store), Store: store})
	}
	return out, nil
}

// profileObject 组织号是门店键，授权对象标识须从受控目录反查。
func (p *ProfileSession) profileObject(store string) string {
	for _, item := range p.x.team.Catalog.Items {
		for _, object := range item.Objects {
			if object.Kind == "STORE" && object.Key == store && object.Group == "" {
				return object.ID
			}
		}
	}
	return ""
}

// mainSegments 一次取齐本次工作的有效主职段，过期或不明确的归属不放行。
func (p *ProfileSession) mainSegments(uses []data.ProfileUse, at time.Time) (map[int64]*ent.HcmPerSegment, error) {
	ids := make([]int64, 0, len(uses))
	for _, use := range uses {
		ids = append(ids, use.Work)
	}
	days, err := p.profileDays(uses, at)
	if err != nil {
		return nil, err
	}
	// 日期列按雇佣原账套业务日筛选，避免驱动把办理时刻转换为主机日期。
	rows, err := p.x.Tx.HcmPerSegment.Query().Where(hcmpersegment.EmploymentIDIn(ids...), hcmpersegment.Kind("PRIMARY"), hcmpersegment.ReplacedByIsNil()).All(p.x.ctx)
	if err != nil {
		return nil, err
	}
	return currentMainSegments(rows, days)
}

// profileDays 批量读取每份工作原账套的时区。
func (p *ProfileSession) profileDays(uses []data.ProfileUse, at time.Time) (map[int64]string, error) {
	ids := make([]int64, 0, len(uses))
	for _, use := range uses {
		ids = append(ids, use.Book)
	}
	books, err := p.x.Tx.HcmBook.Query().Where(hcmbook.TenantID(int64(p.x.Actor.TenantID)), hcmbook.IDIn(ids...)).All(p.x.ctx)
	if err != nil {
		return nil, err
	}
	return profileWorkDays(books, uses, at)
}

// profileWorkDays 由原账套的真实时区计算各份工作业务日。
func profileWorkDays(books []*ent.HcmBook, uses []data.ProfileUse, at time.Time) (map[int64]string, error) {
	zones := map[int64]string{}
	for _, book := range books {
		zones[book.ID] = book.TimeZone
	}
	// 与工作截止计算采用相同业务日。
	days := map[int64]string{}
	for _, use := range uses {
		day, err := orgclock.Day(at, zones[use.Book])
		if err != nil {
			return nil, err
		}
		days[use.Work] = day
	}
	return days, nil
}

// currentMainSegments 每份工作在业务日必须恰有一条生效的主职段。
func currentMainSegments(rows []*ent.HcmPerSegment, days map[int64]string) (map[int64]*ent.HcmPerSegment, error) {
	out := map[int64]*ent.HcmPerSegment{}
	for _, row := range rows {
		day := days[row.EmploymentID]
		if row.ValidFrom.Format(time.DateOnly) > day || row.ValidUntil != nil && row.ValidUntil.Format(time.DateOnly) <= day {
			continue
		}
		// 同一业务日多份主职段意味着范围不明确。
		if out[row.EmploymentID] != nil {
			return nil, ErrConflict
		}
		out[row.EmploymentID] = row
	}
	if len(out) != len(days) {
		return nil, ErrConflict
	}
	return out, nil
}

// Grants 按每份独立授权来源核全部工作，不能跨角色或对象拼接权限。
func (p *ProfileSession) Grants(action, subject string, works []ProfileWork, fields map[string]string) ([]per.ProfileGrant, error) {
	q := profileGrantQuery{actor: p.x.me.Person, member: int64(p.x.me.MembershipID), binding: p.x.me.BindingID,
		action: action, subject: subject, works: works, fields: fields}
	return p.grantsFor(p.x.me, q)
}

// memberGrants 复核原提交人当前仍持有同一份完整授权，换绑或撤权不得沿用。
func (p *ProfileSession) memberGrants(q profileGrantQuery) ([]per.ProfileGrant, error) {
	m := p.findMember(q.actor, q.member, q.binding)
	if m == nil {
		return nil, nil
	}
	return p.grantsFor(m, q)
}

// grantsFor 从指定当前成员取直接与委托授权，调用方已确定业务主体。
func (p *ProfileSession) grantsFor(m *scopeproof.Colleague, q profileGrantQuery) ([]per.ProfileGrant, error) {
	direct := p.directGrants(m, q)
	if err := p.x.approvalDelegates(); err != nil {
		return nil, err
	}
	return p.delegatedGrants(m, direct, q), nil
}

// findMember 只按当前团队的原成员、绑定和自然人对上历史授权。
func (p *ProfileSession) findMember(actor string, member, binding int64) *scopeproof.Colleague {
	for _, m := range p.x.team.Members {
		if int64(m.MembershipID) == member && m.BindingID == binding && m.Person == actor {
			return m
		}
	}
	return nil
}

// directGrants 按分配或直授原件分别形成候选，保留原始授权依据。
func (p *ProfileSession) directGrants(m *scopeproof.Colleague, q profileGrantQuery) []per.ProfileGrant {
	groups := map[string][]scopeproof.Row{}
	// 同一分配或直授原件的多行合并为一份来源。
	for _, row := range m.Rows {
		key := fmt.Sprintf("%d/%d", row.AssignmentID, row.DirectID)
		groups[key] = append(groups[key], row)
	}
	out := []per.ProfileGrant{}
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		g := p.grantSource(m, q, groups[key])
		if g.Authority != "" {
			out = append(out, g)
		}
	}
	return out
}

// delegatedGrants 委托双方分别取得完整范围，并排除本人及委托关系中的同一自然人。
func (p *ProfileSession) delegatedGrants(m *scopeproof.Colleague, direct []per.ProfileGrant, scope profileGrantQuery) []per.ProfileGrant {
	out := append([]per.ProfileGrant{}, direct...)
	for _, d := range p.x.delegates {
		if d.Delegate != workActor(m) || !delegatedScope(d, scope) {
			continue
		}
		out = append(out, p.delegatedFor(m, d, direct, scope)...)
	}
	return out
}

// delegatedFor 一条有效委托为每份直授生成独立代理依据。
func (p *ProfileSession) delegatedFor(m *scopeproof.Colleague, d flow.Delegation, direct []per.ProfileGrant, scope profileGrantQuery) []per.ProfileGrant {
	principalGrants := p.principalGrants(d, scope)
	if len(principalGrants) == 0 {
		return nil
	}
	// 每份直授分别附加同一委托依据，不拼接待办范围。
	out := make([]per.ProfileGrant, 0, len(direct))
	for _, grant := range direct {
		delegated := grant
		delegated.Principal = d.Principal.PersonKey
		delegated.PrincipalWorks = principalGrants[0].Works
		delegated.Delegation = per.ProfileDelegation{ID: p.x.delegationIDs[orgDigest(d)], Member: int64(d.Principal.MemberID), Binding: d.Principal.BindingID, Authority: orgDigest(d)}
		// 核卡来源需同时绑定委托原件与委托方本次实际授权。
		if scope.action == "checkCard" {
			delegated.Delegation.Epoch = principalGrants[0].Epoch
			delegated.Delegation.Authority = orgDigest(d, delegated.Delegation.ID, principalGrants[0].Authority)
		}
		delegated.Authority = orgDigest(grant.Authority, delegated.Delegation.Authority)
		out = append(out, delegated)
	}
	return out
}

// principalGrants 委托关系不替代委托人的当前整份许可。
func (p *ProfileSession) principalGrants(d flow.Delegation, scope profileGrantQuery) []per.ProfileGrant {
	principal := p.x.team.Members[d.Principal.MemberID]
	if principal == nil {
		return nil
	}
	principalGrants := p.directGrants(principal, scope)
	// 委托方也须有一条独立授权覆盖全部在职工作。
	if scope.action == "checkCard" {
		principalGrants = slices.DeleteFunc(principalGrants, func(g per.ProfileGrant) bool { return len(g.Works) != len(scope.works) })
	}
	return principalGrants
}

// grantSource 逐工作检查动作、对象、字段、流程及业务日，只保存获准工作号。
func (p *ProfileSession) grantSource(m *scopeproof.Colleague, q profileGrantQuery, rows []scopeproof.Row) per.ProfileGrant {
	g := per.ProfileGrant{Actor: m.Person, Member: int64(m.MembershipID), Binding: m.BindingID, Epoch: 1,
		Action: q.action, Authority: orgDigest(rows, p.x.team.Catalog.Version)}
	// 授权范围只保留当前仍有效的真实工作。
	for _, work := range q.works {
		if p.grantWork(m, q, work, rows) {
			g.Works = append(g.Works, work.Use.Work)
		}
	}
	if len(g.Works) == 0 {
		return per.ProfileGrant{}
	}
	return g
}

// grantWork 同一来源必须覆盖单个真实工作及本次实际写入字段。
func (p *ProfileSession) grantWork(m *scopeproof.Colleague, q profileGrantQuery, work ProfileWork, rows []scopeproof.Row) bool {
	items := personnelItems(p.x.team.Catalog)
	// 逐条核对象、门店和目录动作，不跨店拼接。
	for _, row := range rows {
		item := items[row.ItemID]
		if !profileCatalogAction(item.Action, q.action) || row.ObjectID != work.Object || row.Kind != "STORE" || row.Key != work.Store || row.Group != "" {
			continue
		}
		profile, err := scopecatalog.NormalizeProfile(item.Profile)
		if err == nil && p.allowedProfile(m, q, work, catalogGrant{profile: profile, row: row}) {
			return true
		}
	}
	return false
}

// allowedProfile 用实际字段掩码验证一条完整许可，不能用声明替代真实变更。
func (p *ProfileSession) allowedProfile(m *scopeproof.Colleague, q profileGrantQuery, work ProfileWork, match catalogGrant) bool {
	// 常规资料读取只按实际在职阶段核权，独立审批另由真实审批单办理。
	if q.read {
		return p.readAllowed(m, q, work, match)
	}
	if q.action == "checkCard" {
		req := p.policyRequest(m, q, work, match.profile)
		req.State, req.Maker, req.Date, req.Fields = "VERIFY", p.cardMaker, p.BusinessDay(), q.fields
		return (per.FieldAccess{Subject: q.subject}).Allows(req, []policy.Grant{approvalGrant(req, match.profile, match.row)})
	}
	if q.action == "approve" {
		return p.approvalAllowed(m, q, work, match)
	}
	return p.editAllowed(m, q, work, match)
}

// policyRequest 按本次实际身份和业务日组织统一授权输入。
func (p *ProfileSession) policyRequest(m *scopeproof.Colleague, q profileGrantQuery, work ProfileWork, profile scopecatalog.Profile) policy.Request {
	return policy.Request{Tenant: int64(p.x.Actor.TenantID), Book: p.x.Actor.BookID, Member: int64(m.MembershipID), At: p.x.Now,
		Menu: "personnel", Action: q.action, Flow: profile.Flow, Node: profile.Node, State: "ACTIVE", Actor: m.Person, Objects: []string{work.Object}}
}

// approvalAllowed 独立审批字段按待审状态与原件用途核验。
func (p *ProfileSession) approvalAllowed(m *scopeproof.Colleague, q profileGrantQuery, work ProfileWork, match catalogGrant) bool {
	req := p.policyRequest(m, q, work, match.profile)
	req.State, req.Maker, req.Date, req.Fields = "PENDING", q.subject, p.BusinessDay(), q.fields
	return policy.Allows(req, []policy.Grant{approvalGrant(req, match.profile, match.row)})
}

// editAllowed 更正原件必须有可追溯的基础资料作为来源，不能只凭混合文件本身。
func (p *ProfileSession) editAllowed(m *scopeproof.Colleague, q profileGrantQuery, work ProfileWork, match catalogGrant) bool {
	req := p.policyRequest(m, q, work, match.profile)
	keys := fieldKeys(q.fields)
	access := per.FieldAccess{Subject: q.subject, UpdateMask: keys, Data: map[string]any{}, Sources: profileSources(q.action)}
	// 掩码与写入叶子一一对应，不能多报或漏报字段。
	for _, key := range keys {
		putFieldLeaf(access.Data, key)
	}
	grant := policy.Grant{Tenant: req.Tenant, Book: match.row.BookID, Member: req.Member, From: req.At, Until: match.row.Until, First: match.row.First, Last: match.row.Last,
		Enabled: true, Menu: req.Menu, Action: q.action, Flow: match.profile.Flow, Node: match.profile.Node, State: match.profile.States, Fields: match.profile.Fields, Ceiling: req.Objects, Objects: req.Objects}
	req.Date = p.BusinessDay()
	return access.Allows(req, []policy.Grant{grant})
}

// readAllowed 只读查询按当前目录资料项、字段用途和业务阶段逐项核对。
func (p *ProfileSession) readAllowed(m *scopeproof.Colleague, q profileGrantQuery, work ProfileWork, match catalogGrant) bool {
	req := p.policyRequest(m, q, work, match.profile)
	req.Date = p.BusinessDay()
	grant := policy.Grant{Tenant: req.Tenant, Book: match.row.BookID, Member: req.Member, From: req.At, Until: match.row.Until, First: match.row.First, Last: match.row.Last,
		Enabled: true, Menu: req.Menu, Action: q.action, Flow: match.profile.Flow, Node: match.profile.Node, State: match.profile.States, Fields: match.profile.Fields, Ceiling: req.Objects, Objects: req.Objects}
	// 当前人员和工作已核实为在职，不借用目录中其他业务步骤。
	access := per.FieldAccess{Subject: q.subject}
	return access.AllowsRead(req, q.fields, []policy.Grant{grant})
}

// fieldKeys 以稳定顺序返回字段键，供掩码和逐叶写入共用。
func fieldKeys(fields map[string]string) []string {
	out := make([]string, 0, len(fields))
	for key := range fields {
		out = append(out, key)
	}
	slices.Sort(out)
	return out
}

// profileCatalogAction 对外授权动作与字段矩阵内部动作保持固定映射。
func profileCatalogAction(catalog, action string) bool {
	mapped := map[string]string{"changePhone": "phone_edit", "requestName": "identity_edit", "requestIdentity": "identity_edit", "requestCard": "card_edit", "checkCard": "card_check"}[action]
	if mapped == "" {
		mapped = action
	}
	return catalog == mapped
}

// profileReadField 现行资料项与可授予该读取的字段矩阵动作。
type profileReadField struct {
	code    string            // 资料项 NAME、PHONE 或 ID
	fields  map[string]string // 该资料项需要的读取用途
	actions []string          // 可覆盖该读取的字段矩阵动作
}

// profileReadSpec 返回三项共用资料的可读动作清单，按职责独立核权。
func profileReadSpec() []profileReadField {
	name := map[string]string{"name": "read"}
	phone := map[string]string{"phone": "read"}
	id := map[string]string{"identity.kind": "read", "identity.number": "read"}
	return []profileReadField{
		{"NAME", name, []string{"requestName", "handle", "storeView"}},
		{"PHONE", phone, []string{"changePhone", "handle", "storeView"}},
		{"ID", id, []string{"requestIdentity", "handle"}},
	}
}

// CurrentReadableFields 用当前会话重算可读资料项，无任何有效授权返回空集合。
func (p *ProfileSession) CurrentReadableFields(person int64) (map[string]bool, error) {
	row, err := p.Person(person)
	if err != nil || row.TenantID != int64(p.x.Actor.TenantID) || row.State != "ACTIVE" {
		return nil, roles.ErrNotFound
	}
	works, err := p.Works(person, p.x.Now)
	if err != nil {
		return nil, err
	}
	// 没有现行工作时不输出任何资料项。
	if len(works) == 0 {
		return nil, nil
	}
	aliases, err := p.Aliases()
	if err != nil {
		return nil, err
	}
	scope := profileReadScope{subject: row.PersonKey, works: works, ids: profileWorkIDList(works), aliases: aliases}
	return p.readableFields(scope), nil
}

// profileReadScope 单次资料读取统一使用的主体和工作范围。
type profileReadScope struct {
	subject string            // 主体自然人键
	works   []ProfileWork     // 全部在职工作
	ids     []int64           // 对应的工作编号
	aliases map[string]string // 归并链
}

// readableFields 逐一收录当前授权覆盖的资料项。
func (p *ProfileSession) readableFields(scope profileReadScope) map[string]bool {
	out := map[string]bool{}
	for _, spec := range profileReadSpec() {
		if p.readableField(scope, spec) {
			out[spec.code] = true
		}
	}
	return out
}

// profileWorkIDList 保持锁内全部在职工作顺序。
func profileWorkIDList(works []ProfileWork) []int64 {
	out := make([]int64, 0, len(works))
	for _, work := range works {
		out = append(out, work.Use.Work)
	}
	return out
}

// readableField 对一项资料逐个职责复算完整授权，本地授权和代理来源均需覆盖全部工作。
func (p *ProfileSession) readableField(scope profileReadScope, spec profileReadField) bool {
	for _, action := range spec.actions {
		grants, err := p.grantsFor(p.x.me, profileGrantQuery{action: action, subject: scope.subject, works: scope.works, fields: spec.fields, read: true})
		if err != nil {
			continue
		}
		if scope.readableGrant(grants, action) {
			return true
		}
	}
	return false
}

// readableGrant 返回是否有一份当前授予覆盖全部工作并满足回避关系。
func (scope profileReadScope) readableGrant(grants []per.ProfileGrant, action string) bool {
	for _, g := range grants {
		if !g.Covers(action, scope.ids) {
			continue
		}
		if g.Independent(scope.aliases, []string{scope.subject}) {
			return true
		}
	}
	return false
}

// Prior 先复核当前授权，再读取同键原命令。
func (p *ProfileSession) Prior(q flow.Request) (*ent.HcmCommand, error) { return p.x.prior(q) }

// Record 在业务事务内登记命令，失败由外层事务统一回滚。
func (p *ProfileSession) Record(q flow.Request, result, outcome string) (*ent.HcmCommand, error) {
	return p.x.record(q, result, outcome)
}

// FinishCommand 只保存非敏感回执，原文和原因不进入结果引用。
func (p *ProfileSession) FinishCommand(cmd *ent.HcmCommand, reply any) error {
	result, err := json.Marshal(reply)
	if err != nil {
		return err
	}
	return p.x.Tx.HcmCommand.UpdateOne(cmd).SetOutcome("COMPLETED").SetResultRef(string(result)).Exec(p.x.ctx)
}

// RecordChange 审计只引用资料版本和事件，不保存敏感值或原因。
func (p *ProfileSession) RecordChange(cmd *ent.HcmCommand, row *ent.HcmPerProfile, before, after string) error {
	event, err := p.x.log(cmd, fmt.Sprint(row.ID), workLog{Before: row.Version - 1, After: row.Version, ReasonDigest: after})
	if err != nil {
		return err
	}
	return p.x.Tx.HcmPerChange.Create().SetTenantID(row.TenantID).SetBookID(valueOf(cmd.BookID)).SetCommandID(cmd.ID).SetNillableRevisionID(row.RevisionID).
		SetObjectKind(row.FieldCode).SetObjectID(row.ID).SetObjectVersion(row.Version).SetBeforeRef(before).SetAfterRef(after).SetEventID(event).Exec(p.x.ctx)
}

// ProfileInFlight 同一人的共用资料修改一次只办一项，待核期间不得并行直改或另提。
func (p *ProfileSession) ProfileInFlight(person int64, subject string) error {
	open, err := p.x.Tx.HcmPerExclusion.Query().Where(hcmperexclusion.TenantID(int64(p.x.Actor.TenantID)), hcmperexclusion.SubjectKey(subject),
		hcmperexclusion.Kind("IDENTITY"), hcmperexclusion.ClosedAtIsNil()).Exist(p.x.ctx)
	if err != nil {
		return err
	}
	if open {
		return ErrConflict
	}
	return nil
}

// ActiveProfile 核实现值版本与对应未清除密文同时存在，供姓名换版核验证件和持卡人依据。
func (p *ProfileSession) ActiveProfile(person int64, field string) (bool, error) {
	rows, err := p.x.Tx.HcmPerProfile.Query().Where(hcmperprofile.TenantID(int64(p.x.Actor.TenantID)), hcmperprofile.PersonID(person),
		hcmperprofile.FieldCode(field), hcmperprofile.ActiveUntilIsNil(), hcmperprofile.SecretIDNotNil()).All(p.x.ctx)
	if err != nil || len(rows) != 1 {
		return false, err
	}
	return p.x.Tx.HcmPerSecret.Query().Where(hcmpersecret.ID(*rows[0].SecretID), hcmpersecret.TenantID(int64(p.x.Actor.TenantID)),
		hcmpersecret.PersonID(person), hcmpersecret.Item(field), hcmpersecret.PurgedAtIsNil(), hcmpersecret.EraseState("OPEN"), hcmpersecret.CipherNotNil()).Exist(p.x.ctx)
}

// VerifyNameDocument 改名前按现行证件核准归属，同名不能代替同证判定。
func (p *ProfileSession) VerifyNameDocument(person int64) error {
	tenant := int64(p.x.Actor.TenantID)
	row, err := p.x.Tx.HcmPerProfile.Query().Where(hcmperprofile.TenantID(tenant), hcmperprofile.PersonID(person),
		hcmperprofile.FieldCode("ID"), hcmperprofile.ActiveUntilIsNil(), hcmperprofile.SecretIDNotNil()).Only(p.x.ctx)
	if err != nil {
		return ErrConflict
	}
	a := data.ProfileAdoption{Keys: p.x.profileStore.Keys, Tenant: tenant, Person: person, Field: "ID", Secret: *row.SecretID}
	return a.RequireDocumentOwner(p.x.ctx, p.x.Tx)
}

// CurrentProfiles 读取指定人员的资料版本，调用方负责业务日和权限过滤。
func (p *ProfileSession) CurrentProfiles(person int64) ([]*ent.HcmPerProfile, error) {
	return p.x.Tx.HcmPerProfile.Query().Where(hcmperprofile.TenantID(int64(p.x.Actor.TenantID)), hcmperprofile.PersonID(person)).Order(ent.Asc(hcmperprofile.FieldID)).All(p.x.ctx)
}

// EntrySubmitted 检查本人及别名是否已有冻结中的入职。
func (p *ProfileSession) EntrySubmitted(person int64, subject string) (bool, error) {
	return data.EntryProfileSubmitted(p.x.ctx, p.x.Tx, data.ProfileSubjectQuery{Tenant: int64(p.x.Actor.TenantID), Person: person, Subject: subject})
}

// ApprovalAction 使用当前真实审批事务执行动作，资料采用在批准事件之后完成。
func (p *ProfileSession) ApprovalAction(q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	id, err := per.RecordID(q.GetCaseId())
	if err != nil {
		return nil, err
	}
	rows, err := p.x.approvalTickets(id)
	if err != nil || len(rows) != 1 {
		return nil, roles.ErrNotFound
	}
	return rows[0].respond(q, write, false)
}

// ApprovalViews 返回本事务实际审批核看适配，缺实现时必须拒绝。
func (p *ProfileSession) ApprovalViews() ApprovalViews { return p.x.approvalViews }

// DayRange 返回账套时区的业务日半开区间，历史资料按业务日重叠查询。
func (p *ProfileSession) DayRange(day string) (time.Time, time.Time, error) {
	loc, err := time.LoadLocation(p.x.team.Book.TimeZone)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	start, err := time.ParseInLocation(time.DateOnly, day, loc)
	if err != nil {
		return time.Time{}, time.Time{}, ErrInvalid
	}
	return start, start.AddDate(0, 0, 1), nil
}

// BusinessDay 返回账套当地业务日，避免服务器时区改写生效日。
func (p *ProfileSession) BusinessDay() string {
	loc, err := time.LoadLocation(p.x.team.Book.TimeZone)
	if err != nil {
		return p.x.Now.Format(time.DateOnly)
	}
	return p.x.Now.In(loc).Format(time.DateOnly)
}

// profileSources 指明更正原件所依据的基础资料，姓名与证件分别取各自主项。
func profileSources(action string) []string {
	if action == "requestName" {
		return []string{"name"}
	}
	if action == "requestIdentity" {
		return []string{"identity.number"}
	}
	return nil
}

// ProfileOnTx 在调用方已锁的真实事务内重建同一登录人的资料会话，供上传守卫锁内复核。
func (s SelfAccess) ProfileOnTx(ctx context.Context, tx *ent.Tx, target ProfileTarget) (*ProfileSession, error) {
	if tx == nil || !s.User.ContextCurrent() || !s.User.SelectionEnabled {
		return nil, ErrForbidden
	}
	snap, err := materialSnapshot(ctx, tx, int64(s.User.TenantID))
	if err != nil {
		return nil, ErrForbidden
	}
	x := &workSession{ctx: ctx, subject: s.User, Editor: roles.Editor{Tx: tx, Actor: s.personnelActor(), AccountSnapshot: snap}}
	if err = x.loadProfileTeam(s); err != nil {
		return nil, err
	}
	return &ProfileSession{x: x}, nil
}

// GrantScope 一次授权复算所需的动作、本人、全部工作与字段。
type GrantScope struct {
	Action  string            // 目录动作或内部映射动作
	Subject string            // 已核自然人
	Works   []ProfileWork     // 全部在职工作
	Fields  map[string]string // 本次实际字段
}

// CheckCardGrants 以实际提交人复核当前登录人的核对来源及读取集合。
func (p *ProfileSession) CheckCardGrants(maker, subject string, works []ProfileWork) ([]per.ProfileGrant, error) {
	p.cardMaker = maker
	fields := cardCheckFields()
	return p.Grants("checkCard", subject, works, fields)
}

// MemberGrants 复算指定成员当前授权，换卡重核不改用核对人的权限。
func (p *ProfileSession) MemberGrants(memberID int64, scope GrantScope) ([]per.ProfileGrant, error) {
	m := p.x.team.Members[uint32(memberID)]
	// 当前团队已无原提交人时，其原授权失效。
	if m == nil {
		return nil, nil
	}
	return p.grantsFor(m, profileGrantQuery{action: scope.Action, subject: scope.Subject, works: scope.Works, fields: scope.Fields})
}
