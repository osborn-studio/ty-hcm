package directory

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"go-wind-admin/pkg/entgo/viewer"
)

// Workflow 对应一次当前登录的流程请求。
type Workflow struct {
	ReviewCard    CardRedispatch    // 换卡继续复用原换卡单与实际核对来源。
	ApprovalViews ApprovalViews     // 本次真实审批的必看件核对，不从请求体取值。
	LegacyClosing func(string) bool // 由服务层设置，仅在锁内认定为旧审批时限制动作。
	Endpoint      string            // 后端固定接口名
	User          identity.Actor    // 原登录与选账代次
	Editor        UserEditor        // 配置权限复验和 Holo 操作入口
	ProfileStore  data.SecretRepo   // 资料采用的同企业密钥，批准时只读
	brief         bool              // 只取待办摘要：不读姓名和工号，也不核配置资格。
}

// workSession 所有候选人和个人权限均取自同一事务。
type workSession struct {
	brief                 bool                  // 只取待办摘要，不读取人员和单据内容。
	deskOwners            map[int64]*caseOwners // 换卡核对复用工作台批量经办记录
	requireApprovalPolicy bool                  // 旧入口停用后，登记单首次送审必须有双人核准原件。
	approvalViews         ApprovalViews         // 沿用同笔企业锁与事务。
	command               *perstore.Command     // 仅已接入人事受理保护的命令使用。
	subject               identity.Actor        // 已登录的目录身份
	leaderCodes           []string              // 只供已核验的负责人调整使用
	roles.Editor
	delegates          []flow.Delegation            // 真实已批委托
	delegationIDs      map[string]int64             // 委托原件索引
	delegationVersions map[int64]int64              // 人事按真实委托版本区分来源。
	files              map[string]workFile          // 已核准材料
	history            orgHistory                   // 同一账套组织基线
	ctx                context.Context              // 只在当前事务中使用
	team               scopeproof.Team              // 当前企业有效身份和权限
	personnelIndex     map[string]scopecatalog.Item // 本次事务已核准的人事目录，逐单仍独立验权。
	me                 *scopeproof.Colleague        // 本人核实身份，可为空
	config             bool                         // 本次核准配置资格
	rules              []*workRule                  // 已发布版本
	profileStore       data.SecretRepo              // 资料采用的同企业密钥
}

// run 规则配置复用全企业管理资格，业务访问另行授权。
func (w Workflow) run(ctx context.Context, config, write bool, fn func(*workSession) error) error {
	if !w.ready(config) {
		return ErrForbidden
	}
	op := w.operation(config, fn)
	op.Write = write
	// 配置操作必须取得涉及账号的完整锁集，普通办理沿用流程锁。
	run := w.Editor.Access.WithWork
	if config {
		run = w.Editor.Access.WithAccounts
	}
	err := workError(run(ctx, w.Editor.Actor, op))
	if errors.Is(err, ErrForbidden) {
		return w.refusal(ctx)
	}
	return err
}

// ready 进入事务前先排除没有选账和没有配置资格的请求。
func (w Workflow) ready(config bool) bool {
	a := w.Editor.Actor
	return w.User.ContextCurrent() && a.SelectionEnabled && a.Choice != nil && (!config || a.Admin)
}

// operation 已核过身份以后的同一段装配：重验账套和权限，再执行读取或办理。
func (w Workflow) operation(config bool, fn func(*workSession) error) roles.AccountOperation {
	return roles.AccountOperation{Run: func(ctx context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
		x := &workSession{brief: w.brief, subject: w.User, ctx: viewer.NewSystemViewerContext(ctx), Editor: roles.Editor{Tx: tx, Actor: w.Editor.Actor, AccountSnapshot: s}}
		if err := x.begin(w, config); err != nil {
			return err
		}
		return fn(x)
	}}
}

// loadWorkTeam 操作前从数据库重验当前账套、账号和成员；配置资格不带来审批权。
func (x *workSession) loadWorkTeam(w Workflow, config bool) error {
	x.approvalViews = w.ApprovalViews
	x.requireApprovalPolicy = w.LegacyClosing != nil
	db, a := x.Tx.Client(), x.Actor
	if err := identity.RecheckBook(x.ctx, db, w.User); err != nil {
		return ErrForbidden
	}
	if err := x.checkAdmin(w, config); err != nil {
		return err
	}
	// 按刚复验过的选账和身份代次装配本次团队。
	k := scopeproof.Key{TenantID: a.TenantID, BookID: a.BookID, MembershipID: a.MembershipID, UserID: a.UserID, Epoch: a.Epoch, Choice: a.Choice, At: x.Now}
	var err error
	if x.team, err = scopeproof.TeamAt(x.ctx, db, k); err != nil {
		return err
	}
	// 同步失效旧索引，不能跨团队或选账复用。
	x.me, x.personnelIndex = x.team.Members[a.MembershipID], nil
	return nil
}

// personnelCatalog 同一工作会话只索引一次目录，不缓存任何成员或单据的授权结论。
func (x *workSession) personnelCatalog() map[string]scopecatalog.Item {
	if x.personnelIndex == nil {
		x.personnelIndex = personnelItems(x.team.Catalog)
	}
	return x.personnelIndex
}

// begin 仅需办理流程时再读取流程树与批准规则。
func (x *workSession) begin(w Workflow, config bool) error {
	x.profileStore = w.ProfileStore
	if err := x.loadWorkTeam(w, config); err != nil {
		return err
	}
	return x.loadFlow()
}

// loadFlow 名单就绪后依次读取流程树、批准规则和委托，页面办理和后台接着办共用。
func (x *workSession) loadFlow() error {
	if err := x.loadTree(); err != nil {
		return err
	}
	if err := x.loadRules(); err != nil {
		return err
	}
	return x.sources()
}

// workError 只暴露稳定业务错误，不向调用人回传数据库原文。
func workError(err error) error {
	var e flow.BizException
	if !errors.As(err, &e) {
		return err
	}
	switch e {
	case flow.ErrForbidden:
		return ErrForbidden
	case flow.ErrInvalid, flow.ErrIncomplete:
		return ErrInvalid
	default:
		return ErrConflict
	}
}

// workActor 不从表单读取账号或人员键。
func workActor(m *scopeproof.Colleague) flow.Actor {
	if m == nil {
		return flow.Actor{}
	}
	return flow.Actor{MemberID: m.MembershipID, PersonKey: m.Person, BindingID: m.BindingID}
}

// checkAdmin 核对配置资格。
func (x *workSession) checkAdmin(w Workflow, config bool) error {
	a := x.Actor
	// 待办摘要用不到配置资格，也不能另开事务去核。
	if a.Admin && !x.brief {
		err := w.Editor.authority(x.ctx, x.Tx, &command{kind: "user", op: Operation{ID: a.UserID}}, true)
		if err != nil && config {
			return err
		}
		x.config = err == nil
	}
	return nil
}
