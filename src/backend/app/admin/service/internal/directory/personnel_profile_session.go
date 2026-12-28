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
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/identity"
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

// ProfileSession 仅在同一个真实事务内暴露资料办理所需能力。
type ProfileSession struct {
	x *workSession
	// cardMaker 只在校对换卡来源时标记经办人，避免候选人自证。
	cardMaker string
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
	// 主店主档缺失时已在上一步拒绝，这里按工作稳定顺序组装。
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
	rows, err := p.x.Tx.HcmPerSegment.Query().Where(hcmpersegment.EmploymentIDIn(ids...), hcmpersegment.Kind("PRIMARY"),
		hcmpersegment.ValidFromLTE(at), hcmpersegment.Or(hcmpersegment.ValidUntilIsNil(), hcmpersegment.ValidUntilGT(at)), hcmpersegment.ReplacedByIsNil()).All(p.x.ctx)
	out := map[int64]*ent.HcmPerSegment{}
	for _, row := range rows {
		out[row.EmploymentID] = row
	}
	if err == nil && len(out) != len(uses) {
		return nil, ErrConflict
	}
	return out, err
}

// GrantScope 一次授权复算所需的动作、本人、全部工作与字段。
type GrantScope struct {
	Action  string        // 目录动作或内部映射动作
	Subject string        // 已核自然人
	Works   []ProfileWork // 全部在职工作
	Fields  []string      // 本次实际字段
}

// Grants 按每份独立授权来源核全部工作，不能跨角色或对象拼接权限。
func (p *ProfileSession) Grants(action, subject string, works []ProfileWork, fields []string) ([]per.ProfileGrant, error) {
	return p.grantsFor(p.x.me, GrantScope{Action: action, Subject: subject, Works: works, Fields: fields})
}

// CheckCardGrants 以实际提交人复核当前登录人的核对来源及读取集合。
func (p *ProfileSession) CheckCardGrants(maker, subject string, works []ProfileWork) ([]per.ProfileGrant, error) {
	p.cardMaker = maker
	fields := []string{"name", "bank.name", "bank.number", "bank.holder", "bank.photo"}
	return p.Grants("checkCard", subject, works, fields)
}

// MemberGrants 复算指定成员当前授权，换卡重核不改用核对人的权限。
func (p *ProfileSession) MemberGrants(memberID int64, scope GrantScope) ([]per.ProfileGrant, error) {
	m := p.x.team.Members[uint32(memberID)]
	// 当前团队已无原提交人时，其原授权失效。
	if m == nil {
		return nil, nil
	}
	return p.grantsFor(m, scope)
}

// grantsFor 同一成员的直授和委托分别保留，不把两种来源合并。
func (p *ProfileSession) grantsFor(m *scopeproof.Colleague, scope GrantScope) ([]per.ProfileGrant, error) {
	if m == nil {
		return nil, ErrForbidden
	}
	direct := p.directGrants(m, scope)
	if err := p.x.approvalDelegates(); err != nil {
		return nil, err
	}
	return p.delegatedGrantsFor(m, direct, scope), nil
}

// directGrants 按分配或直授原件分别形成候选，保留原始授权依据。
func (p *ProfileSession) directGrants(m *scopeproof.Colleague, scope GrantScope) []per.ProfileGrant {
	groups := map[string][]scopeproof.Row{}
	for _, row := range m.Rows {
		key := fmt.Sprintf("%d/%d", row.AssignmentID, row.DirectID)
		groups[key] = append(groups[key], row)
	}
	out := []per.ProfileGrant{}
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		g := p.grantSource(m, scope, groups[key])
		if g.Authority != "" {
			out = append(out, g)
		}
	}
	return out
}

// delegatedGrantsFor 委托双方分别取得完整范围，并排除本人及委托关系中的同一自然人。
func (p *ProfileSession) delegatedGrantsFor(m *scopeproof.Colleague, direct []per.ProfileGrant, scope GrantScope) []per.ProfileGrant {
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
func (p *ProfileSession) delegatedFor(m *scopeproof.Colleague, d flow.Delegation, direct []per.ProfileGrant, scope GrantScope) []per.ProfileGrant {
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
		if scope.Action == "checkCard" {
			delegated.Delegation.Epoch = principalGrants[0].Epoch
			delegated.Delegation.Authority = orgDigest(d, delegated.Delegation.ID, principalGrants[0].Authority)
		}
		delegated.Authority = orgDigest(grant.Authority, delegated.Delegation.Authority)
		out = append(out, delegated)
	}
	return out
}

// principalGrants 委托关系不替代委托人的当前整份许可。
func (p *ProfileSession) principalGrants(d flow.Delegation, scope GrantScope) []per.ProfileGrant {
	principal := p.x.team.Members[d.Principal.MemberID]
	if principal == nil {
		return nil
	}
	principalGrants := p.directGrants(principal, scope)
	// 委托方也须有一条独立授权覆盖全部在职工作。
	if scope.Action == "checkCard" {
		principalGrants = slices.DeleteFunc(principalGrants, func(g per.ProfileGrant) bool { return len(g.Works) != len(scope.Works) })
	}
	return principalGrants
}

// grantSource 逐工作检查动作、对象、字段、流程及业务日，只保存获准工作号。
func (p *ProfileSession) grantSource(m *scopeproof.Colleague, scope GrantScope, rows []scopeproof.Row) per.ProfileGrant {
	g := per.ProfileGrant{Actor: m.Person, Member: int64(m.MembershipID), Binding: m.BindingID, Epoch: 1, Action: scope.Action, Authority: orgDigest(rows, p.x.team.Catalog.Version)}
	for _, work := range scope.Works {
		if p.grantWork(m, scope, work, rows) {
			g.Works = append(g.Works, work.Use.Work)
		}
	}
	if len(g.Works) == 0 {
		return per.ProfileGrant{}
	}
	return g
}

// grantWork 同一来源必须覆盖单个真实工作及本次实际写入字段。
func (p *ProfileSession) grantWork(m *scopeproof.Colleague, scope GrantScope, work ProfileWork, rows []scopeproof.Row) bool {
	items := personnelItems(p.x.team.Catalog)
	for _, row := range rows {
		item := items[row.ItemID]
		if !profileCatalogAction(item.Action, scope.Action) || row.ObjectID != work.Object || row.Kind != "STORE" || row.Key != work.Store || row.Group != "" {
			continue
		}
		profile, err := scopecatalog.NormalizeProfile(item.Profile)
		if err == nil && p.allowedProfile(grantInput{member: m, action: scope.Action, subject: scope.Subject, work: work,
			fields: scope.Fields, profile: profile, row: row}) {
			return true
		}
	}
	return false
}

// allowedProfile 用实际字段掩码验证一条完整许可，不能用声明替代真实变更。
func (p *ProfileSession) allowedProfile(g grantInput) bool {
	q := p.grantRequest(g)
	// 核对只复算读取集合，请求自带用途且必须标明独立经办人。
	if profileGrantState(g.action) != "ACTIVE" {
		q.Fields, q.Maker = profileReadUses(g.fields), p.cardMaker
	}
	zone, err := time.LoadLocation(p.x.team.Book.TimeZone)
	if err != nil {
		return false
	}
	// 业务日按账套时区取，避免同一时刻跨日。
	q.Date = p.x.Now.In(zone).Format(time.DateOnly)
	return p.grantAccess(g).Allows(q, []policy.Grant{grantRow(q, g)})
}

// grantInput 一次候选授权所需的成员、动作、字段和目录行。
type grantInput struct {
	member  *scopeproof.Colleague // 候选人
	action  string                // 对外动作
	subject string                // 本人
	work    ProfileWork           // 工作对象
	fields  []string              // 资料字段
	profile scopecatalog.Profile  // 目录字段与流程
	row     scopeproof.Row        // 授权行
}

// grantRequest 只用可信身份和工作对象构造请求，不接受调用方上下文。
func (p *ProfileSession) grantRequest(g grantInput) policy.Request {
	return policy.Request{Tenant: int64(p.x.Actor.TenantID), Book: p.x.Actor.BookID, Member: int64(g.member.MembershipID), At: p.x.Now,
		Menu: "personnel", Action: g.action, Flow: g.profile.Flow, Node: g.profile.Node, State: profileGrantState(g.action),
		Actor: g.member.Person, Objects: []string{g.work.Object}}
}

// grantAccess 核对只复算读取集合，不借写入形状扩大职责，也不接受自审。
func (p *ProfileSession) grantAccess(g grantInput) per.FieldAccess {
	if profileGrantState(g.action) != "ACTIVE" {
		return per.FieldAccess{Subject: g.subject}
	}
	access := per.FieldAccess{Subject: g.subject, UpdateMask: g.fields, Data: map[string]any{}}
	// 与资料更正保持一致，证明必须同时覆盖所属姓名或证件号码。
	switch g.action {
	case "requestName":
		access.Sources = []string{"name"}
	case "requestIdentity":
		access.Sources = []string{"identity.number"}
	}
	for _, key := range g.fields {
		putFieldLeaf(access.Data, key)
	}
	return access
}

// grantRow 授权窗口沿用实际授权行，字段上限只取目录声明。
func grantRow(q policy.Request, g grantInput) policy.Grant {
	return policy.Grant{Tenant: q.Tenant, Book: g.row.BookID, Member: q.Member, From: q.At, Until: g.row.Until,
		First: g.row.First, Last: g.row.Last, Enabled: true, Menu: q.Menu, Action: q.Action, Flow: q.Flow, Node: q.Node,
		State: g.profile.States, Fields: g.profile.Fields, Ceiling: q.Objects, Objects: q.Objects}
}

// profileReadUses 只给照片类资料原件用途，其余按普通读取复算。
func profileReadUses(fields []string) map[string]string {
	out := make(map[string]string, len(fields))
	for _, key := range fields {
		if key == "bank.photo" {
			out[key] = "original"
			continue
		}
		out[key] = "read"
	}
	return out
}

// profileGrantState 核对动作只在自己声明的业务阶段生效，其余沿用在职。
func profileGrantState(action string) string {
	if action == "checkCard" {
		return "VERIFY"
	}
	return "ACTIVE"
}

// profileCatalogAction 对外授权动作与字段矩阵内部动作保持固定映射。
func profileCatalogAction(catalog, action string) bool {
	mapped := map[string]string{"changePhone": "phone_edit", "requestName": "identity_edit", "requestIdentity": "identity_edit",
		"requestCard": "card_edit", "checkCard": "card_check"}[action]
	if mapped == "" {
		mapped = action
	}
	return catalog == mapped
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
