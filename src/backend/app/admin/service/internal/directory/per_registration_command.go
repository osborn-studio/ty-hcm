// 发单沿用草稿授权、公共命令及审计。调用方只交付已核登记和密封操作，不向浏览器暴露账号选择。
package directory

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// EntryRegistrationCommand 仅供发单服务调用，正文摘要由资料服务在受控边界按规范内容生成。
type EntryRegistrationCommand struct {
	assigned  bool                       // 登记号由服务端生成
	intent    string                     // 正式入口由企业资料密钥签发的业务意图
	Source    *api.PersonnelDraftRequest // 原核准来源及本次请求号
	Direct    *api.PersonnelIssueRequest // 直接发起输入，锁内重新核权与安排
	Request   *api.PersonnelIssueRequest // 正式入口完整请求，锁内重新计算计划和锁键
	Plan      *EntryIssuePlan            // 调用方已核计划，锁内过期时不得替代重算
	Issue     data.EntryIssue            // 已查重的登记及开户依据
	Seal      data.SealEntry             // 调用方已封装的同事务密封
	IssueSeal IssueSeal                  // 正式入口在锁内按本次安排密封的实现
}

// valid 正式入口只认完整请求；旧调用方仍只接受完整草稿或直接依据。
func (q EntryRegistrationCommand) valid() bool {
	// 正式入口按完整请求校验，不再信任调用方锁外计划。
	if q.Request != nil {
		if q.IssueSeal == nil {
			return false
		}
		if q.Request.GetDraft() == nil {
			return validDirectInput(q.Request)
		}
		return validIssueInput(q.Request)
	}
	// 旧调用方仍须提供登记键及密封依赖。
	if q.Issue.Registration.Key == "" || q.Seal == nil && (q.IssueSeal == nil || q.Plan == nil) {
		return false
	}
	if q.Source != nil {
		return q.Direct == nil && validKey(q.Source.RequestId) && q.Issue.Registration.Case > 0
	}
	return q.Direct != nil && q.IssueSeal != nil && q.Plan != nil && validDirectInput(q.Direct)
}

// sealFor 以锁内本次登记构建密封闭包，既有单元测试可继续使用已封装 Seal。
func (q EntryRegistrationCommand) sealFor(issue data.EntryIssue, plan *EntryIssuePlan) data.SealEntry {
	if q.IssueSeal == nil {
		return q.Seal
	}
	p := EntryIssuePlan{Issue: issue}
	if plan != nil {
		p = *plan
		p.Issue = issue
	}
	return p.seal(q.IssueSeal)
}

// RegisterEntry 首次发单唯一写入口，正式请求在锁内重算计划，旧调用方沿用同一命令链。
func (s SelfAccess) RegisterEntry(ctx context.Context, q EntryRegistrationCommand) (int64, error) {
	id, _, err := s.registerEntryPlan(ctx, q)
	return id, err
}

// registerEntryPlan 返回本次实际采用的计划，供正式入口回读办理稿。
func (s SelfAccess) registerEntryPlan(ctx context.Context, q EntryRegistrationCommand) (int64, *EntryIssuePlan, error) {
	if s.Store == nil || !q.valid() {
		return 0, nil, roles.ErrInvalid
	}
	a := s.personnelActor()
	// 正式入口锁前不提交计划，计划、账号和登录名都在锁内重算。
	if q.Request != nil {
		return s.registerRequest(ctx, q, a)
	}
	scope := &data.PERApprovalScope{Tenant: int64(a.TenantID), Book: a.BookID, Case: q.Issue.Registration.Case}
	op := roles.AccountOperation{Write: true, Username: q.Issue.Registration.Login, Related: approvalSubjects(scope)}
	// 沿用已有账号时必须在企业锁之前取得其代次锁。
	if owner := q.Issue.Registration.Owner; owner != nil {
		op.TargetID = owner.User
	}
	w := commandWork{cmd: &perstore.Command{}, op: op}
	w.op.Run = q.legacyRegistrationWork(s, scope, w.cmd)
	if err := w.execute(ctx, s, a); err != nil {
		return 0, nil, err
	}
	return scope.Case, q.Plan, nil
}

// registerRequest 在命令事务内按最新依赖取锁、重算计划并回查原回执。
func (s SelfAccess) registerRequest(ctx context.Context, q EntryRegistrationCommand, a roles.Actor) (int64, *EntryIssuePlan, error) {
	st := &issueRequestState{s: s, q: q, actor: a}
	w := commandWork{cmd: &perstore.Command{}}
	w.op = roles.AccountOperation{Write: true, ResolveUsername: st.resolveUsername, Related: st.related}
	w.op.Run = q.requestWork(s, st, w.cmd)
	if err := w.execute(ctx, s, a); err != nil {
		return 0, nil, err
	}
	if st.scope == nil || st.plan == nil {
		return 0, nil, roles.ErrConflict
	}
	return st.scope.Case, st.plan, nil
}

// issueRequestState 保存本次请求在各事务尝试中的锁内计划与范围。
type issueRequestState struct {
	s     SelfAccess               // 当前办理会话
	q     EntryRegistrationCommand // 本次正式请求
	actor roles.Actor              // 锁内实际成员和账套
	tx    *ent.Tx                  // 当前尝试事务
	plan  *EntryIssuePlan          // 最近一次按当前事务重算的计划
	scope *data.PERApprovalScope   // 与当前计划一致的企业范围
	phase uint8                    // 0 锁前计划，1 已做锁前发现，2 企业锁后重算
}

// resolveUsername 在取账号锁前按当前事务重算实际登录名。
func (st *issueRequestState) resolveUsername(ctx context.Context, tx *ent.Tx) (string, error) {
	st.tx, st.phase = tx, 0
	plan, err := st.planAt(ctx, tx)
	if err != nil {
		return "", err
	}
	st.plan, st.scope = plan, issueScope(st.actor, plan)
	return plan.Issue.Registration.Login, nil
}

// related 账号锁前复用同事务计划，企业锁后重算并与锁前账号集合比对。
func (st *issueRequestState) related(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
	if st.tx != tx {
		st.tx, st.phase = tx, 0
	}
	// 锁前发现复用同事务计划，企业锁后必须重算。
	if err := st.refreshPlan(ctx, tx); err != nil {
		return nil, err
	}
	if st.scope == nil || st.plan == nil {
		return nil, roles.ErrConflict
	}
	ids, err := st.scope.Related(ctx, tx)
	if err != nil {
		return nil, err
	}
	return st.ownerAccounts(ids), nil
}

// refreshPlan 锁后重算计划，锁前复用本次事务已算计划。
func (st *issueRequestState) refreshPlan(ctx context.Context, tx *ent.Tx) error {
	if st.phase == 0 {
		st.phase = 1
		return nil
	}
	plan, err := st.planAt(ctx, tx)
	if err != nil {
		return err
	}
	// 锁内重算结果供后续回调和锁键核对共同使用。
	st.plan, st.scope, st.phase = plan, issueScope(st.actor, plan), 2
	return nil
}

// ownerAccounts 把已有账号并入本次待锁账号集合。
func (st *issueRequestState) ownerAccounts(ids []uint32) []uint32 {
	if owner := st.plan.Issue.Registration.Owner; owner != nil {
		ids = append(ids, owner.User)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// planAt 在当前事务内重算授权、登记、账号归属和用工安排。
func (st *issueRequestState) planAt(ctx context.Context, tx *ent.Tx) (*EntryIssuePlan, error) {
	// 计划使用同一事务和数据库核权时刻。
	now, err := roles.CurrentTime(ctx, tx, st.actor.TenantID)
	if err != nil {
		return nil, err
	}
	w := &workSession{ctx: viewer.NewSystemViewerContext(ctx), subject: st.s.User,
		Editor: roles.Editor{Tx: tx, Actor: st.s.personnelActor(), AccountSnapshot: roles.AccountSnapshot{Now: now}}}
	in := st.q.Request
	// 待发起稿由服务端登记号定位，继续复用直接发单校验。
	if in.GetDraft().GetOrigin() == "PAGE" {
		return w.planPageIssue(st.s, in)
	}
	if in.GetDraft() == nil {
		// 直接发起只按本次请求重算安排和账号归属。
		e := &entrySession{workSession: w, pageSelection: st.q.assigned, input: &api.PersonnelDraftRequest{ObjectId: in.GetTerms().GetStore()}}
		return e.planDirect(st.s, in)
	}
	// 草稿发起按同一原稿和授权重算计划。
	e := &entrySession{workSession: w, input: in.GetDraft()}
	plan, err := e.planIssue(st.s, in, st.q.intent)
	if err != nil {
		return nil, err
	}
	return plan.withRequest(in.GetRequestId())
}

// issueScope 由本次锁内计划确定审批与登记范围。
func issueScope(a roles.Actor, plan *EntryIssuePlan) *data.PERApprovalScope {
	return &data.PERApprovalScope{Tenant: int64(a.TenantID), Book: a.BookID, Case: plan.Issue.Registration.Case}
}

// requestWork 锁内重算计划后按真实分支受理，未知提交只核权查原回执。
func (q EntryRegistrationCommand) requestWork(s SelfAccess, st *issueRequestState, cmd *perstore.Command) func(context.Context, *ent.Tx, roles.AccountSnapshot) error {
	return func(ctx context.Context, tx *ent.Tx, v roles.AccountSnapshot) error {
		if !cmd.LookupOnly() {
			if st.scope == nil {
				return roles.ErrConflict
			}
			// 取得企业锁后复核原单和审批依赖集合未变化。
			if err := checkPersonnelLock(st.scope.Lock(ctx, tx)); err != nil {
				return err
			}
		}
		x := &workSession{ctx: ctx, subject: s.User, command: cmd, Editor: roles.Editor{Tx: tx, Actor: s.personnelActor(), AccountSnapshot: v}}
		if st.plan == nil {
			return roles.ErrConflict
		}
		return q.requestAccept(s, x, st)
	}
}

// requestAccept 按请求是否带稿使用锁内重算后的计划。
func (q EntryRegistrationCommand) requestAccept(s SelfAccess, x *workSession, st *issueRequestState) error {
	if err := q.checkOldStaff(x, st.plan.Issue.Registration); err != nil {
		return err
	}
	if q.Request.GetDraft() == nil || q.Request.GetDraft().GetOrigin() == "PAGE" {
		// 直接发起使用锁内重算计划，不再读取锁外安排。
		e := &entrySession{workSession: x, input: &api.PersonnelDraftRequest{ObjectId: q.Request.GetTerms().GetStore()}}
		return q.acceptDirectPlan(e, st.plan, st.scope)
	}
	e := &entrySession{workSession: x, input: q.Request.GetDraft()}
	if err := e.authorize(s); err != nil {
		return err
	}
	return e.acceptRegistration(q, st.plan)
}

// legacyRegistrationWork 旧调用方保留原锁和授权路径，不改变既有仓储断言。
func (q EntryRegistrationCommand) legacyRegistrationWork(s SelfAccess, scope *data.PERApprovalScope, cmd *perstore.Command) func(context.Context, *ent.Tx, roles.AccountSnapshot) error {
	return func(ctx context.Context, tx *ent.Tx, v roles.AccountSnapshot) error {
		if !cmd.LookupOnly() {
			if err := checkPersonnelLock(scope.Lock(ctx, tx)); err != nil {
				return err
			}
		}
		x := &workSession{ctx: ctx, subject: s.User, command: cmd, Editor: roles.Editor{Tx: tx, Actor: s.personnelActor(), AccountSnapshot: v}}
		e := &entrySession{workSession: x, input: q.Source}
		if err := e.authorize(s); err != nil {
			return err
		}
		return e.acceptRegistration(q, q.Plan)
	}
}

// acceptDirectPlan 使用锁内计划回查原命令或完成首次发单。
func (q EntryRegistrationCommand) acceptDirectPlan(e *entrySession, plan *EntryIssuePlan, scope *data.PERApprovalScope) error {
	// 正式入口以本次带密钥的选择核对原受理。
	if q.intent != "" {
		plan.Digest = q.intent
	}
	req := e.directRequest(q.Request, plan)
	saved, err := e.prior(req)
	if err != nil {
		return err
	}
	// 直接发起的回执保存原单号，重试时据此回读当前办理稿。
	if saved != nil {
		id, err := strconv.ParseInt(saved.ResultRef, 10, 64)
		if err != nil || id <= 0 {
			return roles.ErrConflict
		}
		scope.Case = id
		return nil
	}
	// 首次受理才检查草稿占用，不能阻断原命令回放。
	if err = e.checkPageNumber(q.Request); err != nil {
		return err
	}
	return e.issueDirect(q, req, plan, scope)
}

// directRequest 命令键只含服务端登记和本次可见请求号。
func (e *entrySession) directRequest(in *api.PersonnelIssueRequest, plan *EntryIssuePlan) flow.Request {
	return flow.Request{TenantID: plan.Issue.Registration.Tenant, BookID: plan.Issue.Registration.Book,
		ActorKey: e.personnelActor(plan.Issue.Binding), ActionCode: "PER_ENTRY_ISSUE", ObjectKey: "entry:" + plan.Issue.Registration.Key,
		RequestKey: in.GetRequestId(), Digest: plan.Digest}
}

// RegisteredIssue 在调用方已加锁、已核权的首次发单事务内提交命令、开户和事件。
type RegisteredIssue struct {
	Actor   roles.Actor     // 调用方当前已锁会话
	Request flow.Request    // 命令动作、对象键、请求号和摘要
	Issue   data.EntryIssue // 已核登记、填写范围及开户依据
	Seal    data.SealEntry  // 同事务密封
}

// IssueRegistered 复用同一发单命令和开户核心，供批量导入等非 HTTP 入口在同一事务接入。
func IssueRegistered(ctx context.Context, tx *ent.Tx, q RegisteredIssue) (int64, int64, error) {
	if !registeredValid(tx, q) {
		return 0, 0, roles.ErrInvalid
	}
	e := registeredSession(ctx, tx, q)
	saved, err := e.prior(q.Request)
	if err != nil {
		return 0, 0, err
	}
	if saved != nil {
		return registeredReplay(saved)
	}
	return registeredCommit(e, tx, q)
}

// registeredValid 只接受已核动作、请求号、登记键和密封操作。
func registeredValid(tx *ent.Tx, q RegisteredIssue) bool {
	return tx != nil && q.Seal != nil && q.Issue.Registration.Key != "" && q.Request.ActionCode == "PER_ENTRY_ISSUE" && validKey(q.Request.RequestKey)
}

// registeredSession 沿用调用方已锁事务，事件账套以原请求为准。
func registeredSession(ctx context.Context, tx *ent.Tx, q RegisteredIssue) *entrySession {
	actor := q.Actor
	actor.BookID = q.Request.BookID
	return &entrySession{workSession: &workSession{ctx: viewer.NewSystemViewerContext(ctx), Editor: roles.Editor{Tx: tx, Actor: actor}}}
}

// registeredReplay 已提交命令只返回原单号和命令号。
func registeredReplay(saved *ent.HcmCommand) (int64, int64, error) {
	id, err := strconv.ParseInt(saved.ResultRef, 10, 64)
	if err != nil || id <= 0 {
		return 0, 0, roles.ErrConflict
	}
	return id, saved.ID, nil
}

// registeredCommit 同一事务写命令、开户、结果回写和审计事件。
func registeredCommit(e *entrySession, tx *ent.Tx, q RegisteredIssue) (int64, int64, error) {
	// 命令必须先取得编号供登记和通知引用。
	cmd, err := e.record(q.Request, "pending", "ACCEPTED")
	if err != nil {
		return 0, 0, err
	}
	v := q.Issue
	v.Registration.Command = cmd.ID
	// 开户、登记、在原单和密封统一由仓储执行。
	id, err := data.IssueEntry(e.ctx, tx, v, q.Seal)
	if err != nil {
		return 0, 0, err
	}
	// 结果回写和审计与开户同事务，失败整笔回滚。
	if err = tx.HcmCommand.UpdateOneID(cmd.ID).SetResultRef(fmt.Sprint(id)).Exec(e.ctx); err != nil {
		return 0, 0, err
	}
	cmd.ResultRef = fmt.Sprint(id)
	if _, err = e.log(cmd, "case:"+fmt.Sprint(id), workLog{Receipt: id}); err != nil {
		return 0, 0, err
	}
	return id, cmd.ID, nil
}

// issueDirect 首次发单在同一事务写入命令、账号、登记、原单和在办。
func (e *entrySession) issueDirect(q EntryRegistrationCommand, req flow.Request, plan *EntryIssuePlan, scope *data.PERApprovalScope) error {
	id, _, err := IssueRegistered(e.ctx, e.Tx, RegisteredIssue{Actor: e.Actor, Request: req, Issue: plan.Issue, Seal: q.sealFor(plan.Issue, plan)})
	if err != nil {
		return err
	}
	scope.Case = id
	return nil
}

// acceptRegistration 先查核准门店和原经办，重放也不可借用他人的请求。
func (e *entrySession) acceptRegistration(q EntryRegistrationCommand, plan *EntryIssuePlan) error {
	if plan == nil {
		plan = &EntryIssuePlan{Issue: q.Issue}
	}
	// 当前修订必须仍由本次经办持有且版本一致。
	v := plan.Issue
	r, err := e.readOwned(v.Revision)
	if err != nil {
		return err
	}
	a := &v.Registration
	// 原稿、门店、公司和原单必须来自同一核准范围。
	if r.row.CaseID != a.Case || e.store != fmt.Sprint(v.Store) || e.company != a.Company {
		return roles.ErrConflict
	}
	a.Tenant, a.Book, a.Issuer, a.At = e.Actor.TenantID, e.Actor.BookID, e.owner.MemberID, e.Now
	v.Binding = e.owner.BindingID
	return e.issueOrReplay(v, q.sealFor(v, plan), plan.Digest)
}

// issueOrReplay 回执只能对应同一修订，重传不会再次密封和开户。
func (e *entrySession) issueOrReplay(v data.EntryIssue, seal data.SealEntry, intent string) error {
	req := e.registrationRequest(v, intent)
	saved, err := e.prior(req)
	if err != nil {
		return err
	}
	if saved != nil {
		if saved.ResultRef != fmt.Sprint(v.Revision) {
			return roles.ErrConflict
		}
		return nil
	}
	return e.issueRegistration(req, v, seal)
}

// registrationRequest 不把登录名和姓名写进命令，绑定经办、原稿、账号选择摘要及填写方式。
func (e *entrySession) registrationRequest(v data.EntryIssue, intent string) flow.Request {
	a := v.Registration
	digest := orgDigest(a.Key, a.ScopeDigest, a.BodyDigest, v.Store, v.Revision, v.Expected, v.DocketVersion, v.Mode, v.Start, v.Writable, e.digest)
	// 旧式内部命令没有发单页面，保留其原有受理口径。
	if intent != "" {
		digest = orgDigest(digest, intent)
	}
	return flow.Request{TenantID: a.Tenant, BookID: a.Book, ActorKey: e.personnelActor(v.Binding), ActionCode: "PER_ENTRY_ISSUE",
		ObjectKey: fmt.Sprintf("case:%d", a.Case), RequestKey: e.input.RequestId, Digest: digest}
}

// issueRegistration 受理号先供开户和通知引用，失败由外层整笔回滚。
func (e *entrySession) issueRegistration(req flow.Request, v data.EntryIssue, seal data.SealEntry) error {
	c, err := e.record(req, fmt.Sprint(v.Revision), "COMPLETED")
	if err != nil {
		return err
	}
	v.Registration.Command = c.ID
	// 已核准本人须在原命令事务关联到办理登记。
	v.Registration.AfterVerified = data.AssociateEntry(v.Registration.Tenant)
	id, err := data.IssueEntry(e.ctx, e.Tx, v, seal)
	if err != nil {
		return err
	}
	row, err := e.Tx.HcmPerDocket.Query().Where(d.TenantID(c.TenantID), d.BookID(req.BookID), d.CaseID(id), d.RevisionID(v.Revision)).Only(e.ctx)
	if err != nil {
		return err
	}
	return e.registrationEvent(c, row)
}

// registrationEvent 同一登记另键重传只留回查事件，不再登记一次变更。
func (e *entrySession) registrationEvent(c *ent.HcmCommand, row *ent.HcmPerDocket) error {
	event, err := e.log(c, c.ObjectKey, workLog{After: row.Version, Receipt: row.ID})
	if err != nil {
		return err
	}
	current, err := e.Tx.HcmPerInvolvement.Query().Where(i.CommandID(c.ID), i.RevisionID(row.RevisionID), i.RoleCode("HANDLER")).Exist(e.ctx)
	if err != nil || !current {
		return err
	}
	return e.Tx.HcmPerChange.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetRevisionID(row.RevisionID).SetCommandID(c.ID).
		SetEventID(event).SetObjectKind("DOCKET").SetObjectID(row.ID).SetObjectVersion(row.Version).SetAfterRef(fmt.Sprintf("docket:%d:%d", row.ID, row.Version)).Exec(e.ctx)
}
