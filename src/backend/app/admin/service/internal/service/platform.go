// Package service 将平台统一身份和业务类型转换为 Protobuf 服务。
package service

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/agenttoken"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/feishu"
	"log"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	kerr "github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/transport"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminchange"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/loginname"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/throttle"
)

// 免登录接口的次数限制只在服务内部传递，由各入口换成自己的错误格式。
var (
	errGateMissing  = errors.New("登录限速未装配")
	errLoginSource  = errors.New("source")  // 来源合计已满，文字即日志中的规则名。
	errLoginAccount = errors.New("account") // 账号次数已满，文字即日志中的规则名。
)

// Management 由 Wire 装配当前平台的两类授权办理入口。
type Management struct {
	Directory   *directory.Store   // 隔离通用目录
	Allocations *allocation.Store  // 成员业务范围
	Authority   *adminchange.Store // 管理人交接
	Recognition LocalRecognition   // 启动装配的本机识别配置
}

// Platform 所有方法复用同一会话管理器和角色仓储。
type Platform struct {
	EntryDocuments func(kind, number string) bool // 另行批准的非居民证件规则，未装配时按通用文本规则。
	Materials      func(int64) data.SecretRepo    // 按已选企业提供独立密钥和用途守卫。
	Database       *ent.Client                    // 本人入口的独立事务，不使用普通选账锁。
	ApprovalViews  directory.ApprovalViews        // 批次 3 接入材料服务，未接入时不认定核看。
	TrustedProxies []netip.Prefix                 // 启动时核准的代理网段，为空时不读任何转发头。
	Feishu         *feishu.Login                  // 飞书登录，没有开启或配置不全时为空，飞书接口全部拒绝。
	Agent          *agenttoken.Service            // AI 接入的个人令牌，没有装配时按没有开启处理。
	AgentReads     http.Handler                   // AI 接入的四个只读接口，没有接上时返回 404。
	gate           *throttle.Gate                 // 登录、续期和激活的次数限制，未装配时拒绝。
	legacyDisabled bool                           // 启动时固定的旧入口切换状态
	recognition    LocalRecognition               // 启动时装配的本机识别配置
	directory      *directory.Store               // 通用目录
	authority      *adminchange.Store             // 管理员变更
	allocations    *allocation.Store              // 业务上限与成员授权
	auth           *identity.Manager
	roles          *roles.Store    // 平台角色
	accounts       *accounts.Store // 企业账号
}

// NewPlatform 从 Wire 注入共享组件。
func NewPlatform(a *identity.Manager, r *roles.Store, u *accounts.Store, m Management) *Platform {
	return &Platform{gate: throttle.NewGate(time.Now), legacyDisabled: legacyOff(), recognition: m.Recognition, directory: m.Directory, auth: a, roles: r, accounts: u, allocations: m.Allocations, authority: m.Authority}
}

// RecognitionConfig 返回启动时装配的本机识别配置，资料守卫缺失时明确停用。
func (s *Platform) RecognitionConfig() LocalRecognition {
	if s == nil {
		return LocalRecognition{}
	}
	cfg := s.recognition
	if cfg.Enabled && !s.recognitionMaterials() {
		return recognitionDisabled(cfg.Slots)
	}
	return cfg
}

// recognitionMaterials 只探测全局资料守卫，不按探测租户要求企业密钥。
func (s *Platform) recognitionMaterials() bool {
	return s != nil && s.Materials != nil && recognitionWiringReady(s.Materials(0))
}

// token 只从请求头读取凭据，不接收查询参数。
func token(ctx context.Context) string {
	tr, ok := transport.FromServerContext(ctx)
	if !ok {
		return ""
	}
	parts := strings.Fields(tr.RequestHeader().Get("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}

// 只向调用方返回分类错误。日志不写请求体、姓名、凭据或 SQL。
func failure(err error) error {
	return platformFailure(err, true)
}

// platformFailure 复用原平台分类，人事链路禁用含原始堆栈的通用故障日志。
func platformFailure(err error, report bool) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, identity.ErrUnauthenticated):
		return kerr.Unauthorized("SESSION_INVALID", "登录信息无效或已失效")
	case errors.Is(err, roles.ErrForbidden):
		return kerr.Forbidden("ROLE_FORBIDDEN", "无角色管理权限")
	case errors.Is(err, roles.ErrInvalid):
		return kerr.BadRequest("ROLE_INVALID", "请检查角色内容和当前状态")
		// 沿用原有的缺失、预置和冲突原因码。
	case errors.Is(err, roles.ErrNotFound):
		return kerr.NotFound("ROLE_NOT_FOUND", "角色不存在或不可访问")
	case errors.Is(err, roles.ErrPresets):
		return kerr.Conflict("ROLE_PRESETS_REVIEW", "企业预设角色不完整或名称、编码冲突，请核对后再办理")
	case errors.Is(err, roles.ErrConflict):
		return kerr.Conflict("ROLE_CONFLICT", "角色重名、配置已更新或预览已过期，请刷新后重试")
	default:
		return platformUnavailable(err, report)
	}
}

// platformUnavailable 非人事调用保持原平台异常上报方式。
func platformUnavailable(err error, report bool) error {
	if report {
		log.Printf("PLAT_UNAVAILABLE %T\n%s", err, debug.Stack())
	}
	return kerr.ServiceUnavailable("PLAT_UNAVAILABLE", "服务暂不可用，请稍后重试")
}

// 登录成功时只返回标准令牌字段。
func reply(t identity.Tokens, err error) (*api.TokenReply, error) {
	if err != nil {
		return nil, failure(err)
	}
	return &api.TokenReply{AccessToken: t.Access, RefreshToken: t.Refresh, ExpiresIn: t.ExpiresIn, RefreshExpiresIn: t.RefreshExpiresIn}, nil
}

// Login 沿用平台账号与加密口令，先占次数再核对口令。
func (s *Platform) Login(ctx context.Context, in *api.LoginRequest) (*api.TokenReply, error) {
	// 来源合计先于参数校验，无效请求同样计入。
	if err := s.visit(ctx, errLoginSource); err != nil {
		return nil, loginFailure(err)
	}
	if in.GrantType != "password" || !loginname.Valid(in.Username) || len(in.Password) > 1024 {
		return nil, failure(identity.ErrUnauthenticated)
	}
	// 账号名按原文计数，与查询账号的匹配方式一致。受限时不再核对口令。
	if wait, ok := s.gate.Login(ctx, in.Username); !ok {
		retryAfter(ctx, wait)
		return nil, loginFailure(errLoginAccount)
	}
	out, err := s.auth.Login(ctx, in.Username, in.Password)
	s.settleLogin(ctx, in.Username, err)
	return reply(out, err)
}

// visit 占用一次来源合计，已满时写好重试时间并返回入口指定的原因。
func (s *Platform) visit(ctx context.Context, busy error) error {
	// 缺少限速时不能放行免登录请求。
	if s.gate == nil {
		return errGateMissing
	}
	if wait, ok := s.gate.Visit(ctx); !ok {
		retryAfter(ctx, wait)
		return busy
	}
	return nil
}

// settleLogin 按核对结果处理已占的次数，只有身份拒绝才保留为一次错误。
func (s *Platform) settleLogin(ctx context.Context, account string, err error) {
	switch {
	case err == nil:
		s.gate.LoginPassed(ctx, account)
	case !errors.Is(err, identity.ErrUnauthenticated):
		// 数据库故障没有得出口令结论，不能把人锁住。
		s.gate.LoginRefund(ctx, account)
	}
}

// loginFailure 受限时的返回不区分账号是否存在，日志只写规则名。
func loginFailure(err error) error {
	if errors.Is(err, errLoginSource) || errors.Is(err, errLoginAccount) {
		log.Printf("PLAT_LOGIN_THROTTLED rule=%v", err)
		return kerr.New(429, "LOGIN_TOO_FREQUENT", "登录太频繁，请稍后再试")
	}
	return failure(err)
}

// retryAfter 在返回 429 之前写入重试秒数，非 HTTP 调用没有应答头，直接跳过。
func retryAfter(ctx context.Context, wait time.Duration) {
	tr, ok := transport.FromServerContext(ctx)
	if !ok {
		return
	}
	tr.ReplyHeader().Set("Retry-After", strconv.Itoa(throttle.Seconds(wait)))
}

// Refresh 校验并轮换会话，只计入来源合计。
func (s *Platform) Refresh(ctx context.Context, in *api.RefreshRequest) (*api.TokenReply, error) {
	// 受限时不读取续期令牌，到时间后仍可继续使用。
	if err := s.visit(ctx, errLoginSource); err != nil {
		return nil, loginFailure(err)
	}
	if in.GrantType != "refresh_token" || len(in.RefreshToken) > 1024 {
		return nil, failure(identity.ErrUnauthenticated)
	}
	return reply(s.auth.Refresh(ctx, in.RefreshToken))
}

// Logout 只注销当前设备的会话。
func (s *Platform) Logout(ctx context.Context, _ *api.Empty) (*api.Empty, error) {
	return &api.Empty{}, failure(s.auth.Logout(ctx, token(ctx)))
}

// 管理入口只取决于当前有效的管理能力。
func home(a identity.Actor) string {
	if a.Admin {
		return "/hcm/roles"
	}
	return "/hcm/home"
}

// Me 只提供当前会话持有人的基础资料。
func (s *Platform) Me(ctx context.Context, _ *api.Empty) (*api.Profile, error) {
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, failure(err)
	}
	landingPath, e := s.landing(ctx, a)
	if e != nil {
		return nil, e
	}
	return &api.Profile{Id: a.UserID, Username: a.Username, Realname: a.Realname, Roles: a.Roles,
		TenantId: a.TenantID, MembershipId: a.MembershipID, HomePath: landingPath,
		ManagementState: a.ManagementState, ManagementBookName: a.ManagementBookName}, nil
}

// Permissions 当前开放平台账号与角色管理，不授予业务数据。
func (s *Platform) Permissions(ctx context.Context, _ *api.Empty) (*api.Codes, error) {
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, failure(err)
	}
	out := &api.Codes{}
	if s.Directory() != nil {
		out.Codes, err = s.directoryCodes(ctx, a)
		return out, dirFailure(err)
	}
	if a.Admin {
		out.Codes = []string{"hcm:role:read", "hcm:role:manage", "hcm:account:read", "hcm:account:manage"}
	}
	return out, nil
}

// Menu 服务端从同一份身份生成可访问路由。
func (s *Platform) Menu(ctx context.Context, _ *api.Empty) (*api.Routes, error) {
	log.Print("【平台-导航查询】请求={}")
	// 仅新版导航支持本人专用凭据，旧响应沿用原路。
	if s.Workspace() && personnelVersion(ctx, "3") {
		return s.pageMenu(ctx)
	}
	return s.legacyMenu(ctx)
}

// legacyMenu 原版本菜单保留原始排序和路由。
func (s *Platform) legacyMenu(ctx context.Context) (*api.Routes, error) {
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, failure(err)
	}
	if s.Directory() != nil {
		codes, e := s.directoryCodes(ctx, a)
		// 目录权限读取失败时不返回部分菜单，避免误示办理入口。
		if e != nil {
			return nil, dirFailure(e)
		}
		return s.personnelNavigation(ctx, a, s.navigation(codes))
	}
	root := &api.Route{Name: "Hcm", Path: "/hcm", Component: "BasicLayout", Redirect: home(a),
		Meta: &api.RouteMeta{Title: "人事管理", Icon: "lucide:building-2"}}
	root.Children = []*api.Route{route("HcmHome", "home", "工作台", "lucide:layout-dashboard")}
	if a.Admin {
		root.Children = append(root.Children, route("HcmRoles", "roles", "角色与权限", "lucide:users"),
			route("HcmAccounts", "accounts", "用户管理", "lucide:contact-round"))
	}
	return &api.Routes{Items: []*api.Route{root}}, nil
}

// 页面路径和组件名称均为受控值。
func route(name, slug, title, icon string) *api.Route {
	p := "/hcm/" + slug
	return &api.Route{Name: name, Path: p, Component: p + "/index", Meta: &api.RouteMeta{Title: title, Icon: icon}}
}
