// Package server 在本机监听 Kratos HTTP 服务。
package server

import (
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"log"
	"os"
	"path"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2/transport/http"
	admin "go-wind-admin/api/gen/go/admin/service/v1"
	"go-wind-admin/app/admin/service/internal/agenttoken"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/app/admin/service/internal/throttle"
	stdhttp "net/http"
)

// encodeCapabilities 保持旧版能力响应只有原字段，避免默认补入空的名册专用集合。
func encodeCapabilities(w stdhttp.ResponseWriter, r *stdhttp.Request, v any) error {
	// 页面冲突仍按成功正文的权限投影返回最新稿，禁止补全无权字段。
	if draft, ok := v.(*api.EntryPageDraftReply); ok {
		return encodePageDraft(w, r, draft)
	}
	// 页面新增的无权列不序列化。
	v, err := trimPage(r, v)
	if err != nil {
		return err
	}
	out, ok := v.(*api.PersonnelCapabilitiesReply)
	// 其余请求与有专用项的应答保持原编码策略。
	if ok && len(out.RosterEntries) == 0 {
		codec, _ := http.CodecForRequest(r, "Accept")
		if codec.Name() == "json" {
			raw, err := protojson.Marshal(out)
			if err != nil {
				return err
			}
			v = json.RawMessage(raw)
		}
	}
	return http.DefaultResponseEncoder(w, r, v)
}

// NewHTTP 只注册由 Protobuf 导出的接口。
func NewHTTP(svc *service.Platform) *http.Server {
	return newHTTP(svc, site{addr: localAddress(os.Getenv, svc.Directory() != nil), limits: defaultLimits()})
}

// newHTTP 由受控装配选择监听地址和额外设施，复用原路由与限流。
func newHTTP(svc *service.Platform, at site, filters ...http.FilterFunc) *http.Server {
	// 时限在最外层，先选择恢复策略，再按运行模式装配业务路由。
	outer := []http.FilterFunc{at.limits.guard, agentAccess(svc), modeFilter(svc), trackSource(svc)}
	s := http.NewServer(http.Address(at.addr), http.Timeout(10*time.Second),
		http.Middleware(personnelRecovery()), http.Filter(append(outer, filters...)...), http.ResponseEncoder(encodeCapabilities))
	at.limits.apply(s.Server)
	registerDirectory(s, svc)
	admin.RegisterHcmPlatformHTTPServer(s, svc)
	// 飞书登录始终注册，是否可用由启动配置决定，没有开启时各接口自行拒绝。
	admin.RegisterFeishuLoginHTTPServer(s, svc)
	// AI 接入的网页接口同样始终注册，没有开启时看短码和允许自行拒绝。
	admin.RegisterAgentAccessHTTPServer(s, svc)
	// 本人改密码和用凭据设新密码与登录一样始终可用，不看有没有选账。
	admin.RegisterSelfPasswordHTTPServer(s, svc)
	registerPersonnel(s, svc)
	// 本人表单入口按设计 15.4 单独按装配条件注册，不进入免登录名单也不走普通选账。
	if svc.Database != nil {
		admin.RegisterPersonnelSelfHTTPServer(s, svc)
	}
	return s
}

// modeFilter 纯目录模式只开放通用管理和基础登录，其余模式只限制正文。
func modeFilter(svc *service.Platform) http.FilterFunc {
	if svc.Directory() != nil && !svc.Workspace() {
		return directoryOnly
	}
	return limit
}

// agentAccess 接管 /agent/v1/，放在最外层，令牌不会进入网页接口的路由和日志。开关在启动装配时才定，每次请求再读。
func agentAccess(svc *service.Platform) http.FilterFunc {
	own := trackSource(svc)(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) { svc.Agent.Serve(w, r, svc.AgentReads) }))
	return func(next stdhttp.Handler) stdhttp.Handler {
		return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			if agenttoken.Owns(r) {
				own.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// trackSource 判定来源地址供次数限制使用，不拒绝请求，也不写日志。
func trackSource(svc *service.Platform) http.FilterFunc {
	return func(next stdhttp.Handler) stdhttp.Handler {
		return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			// 取不到来源时原样放行，由各入口只按账号或票据号限制。
			if addr, ok := throttle.Identify(r, svc.TrustedProxies); ok {
				r = r.WithContext(throttle.With(r.Context(), addr))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// registerPersonnel 仅在启用选账的整合服务上注册人员入口。
func registerPersonnel(s *http.Server, svc *service.Platform) {
	if svc.Directory() != nil && svc.BooksEnabled() {
		admin.RegisterEnterprisePersonnelHTTPServer(s, svc)
		admin.RegisterPersonnelPagesHTTPServer(s, svc)
		admin.RegisterPersonnelMoveHTTPServer(s, svc)
		// 审批读取仅在人员服务已启用时注册。
		registerApprovalPages(s, svc)
		admin.RegisterPersonnelRelationHTTPServer(s, svc)
		admin.RegisterPersonnelAssignmentHTTPServer(s, svc)
		admin.RegisterPersonnelExitHTTPServer(s, svc)
		admin.RegisterPersonnelStewardsHTTPServer(s, svc)
		admin.RegisterPersonnelFieldsHTTPServer(s, svc)
		admin.RegisterPersonnelRecordsHTTPServer(s, svc)
		registerOpening(s, svc)
		// 同名、资料更正及随源分支带入的名单入口仅在选账环境装配。
		admin.RegisterNameReviewHTTPServer(s, svc)
		admin.RegisterPersonnelDailyHTTPServer(s, svc)
		admin.RegisterPersonnelIntakeHTTPServer(s, svc)
		admin.RegisterPersonnelProfileHTTPServer(s, svc)
		registerEntryServices(s, svc)
	}
}

// registerApprovalPages 审批对照和处置名单分别由本人步骤授权。
func registerApprovalPages(s *http.Server, svc *service.Platform) {
	admin.RegisterPersonnelPageCompareHTTPServer(s, svc)
	admin.RegisterPersonnelReassignmentHTTPServer(s, svc)
}

// registerOpening 同一选账开关下装配历史受理和启用名单。
func registerOpening(s *http.Server, svc *service.Platform) {
	admin.RegisterPersonnelLegacyHTTPServer(s, svc)
	admin.RegisterPersonnelOpeningHTTPServer(s, svc)
	admin.RegisterPersonnelOpeningPageHTTPServer(s, svc)
}

// registerEntryServices 在选账模式下装配入职办理、报到、跟进和核验入口。
func registerEntryServices(s *http.Server, svc *service.Platform) {
	// 本人入口只核登录令牌与单据，不从当前选择的账套推断本人。
	admin.RegisterPersonnelEntryHTTPServer(s, svc)
	admin.RegisterPersonnelMyProfileHTTPServer(s, svc)
	admin.RegisterPersonnelReissueHTTPServer(s, svc)
	// 当面激活的三个入口共用同一登录会话和命令事务。
	admin.RegisterPersonnelActivationHTTPServer(s, svc)
	// 注册页面准备动作。
	admin.RegisterPersonnelPageDraftHTTPServer(s, svc)
	admin.RegisterPersonnelPreparationHTTPServer(s, svc)
	admin.RegisterPersonnelIssueHTTPServer(s, svc)
	admin.RegisterPersonnelArrivalHTTPServer(s, svc)
	admin.RegisterPersonnelRescheduleHTTPServer(s, svc)
	admin.RegisterPersonnelFollowupHTTPServer(s, svc)
	// 代录、逐项核验、当面核对和审批原件核看同样只在选账整合服务注册。
	admin.RegisterPersonnelVerifyHTTPServer(s, svc)
}

// registerDirectory 选账模式独立启用共享的企业入口。
func registerDirectory(s *http.Server, svc *service.Platform) {
	if d := svc.Directory(); d != nil {
		admin.RegisterPlatformDirectoryHTTPServer(s, d)
		if svc.BooksEnabled() {
			admin.RegisterEnterpriseBooksHTTPServer(s, svc)
			admin.RegisterEnterpriseRolesHTTPServer(s, svc)
			admin.RegisterEnterpriseUsersHTTPServer(s, svc)
			// 账号和员工档案对应，一人提交，另一人核对。
			admin.RegisterPersonLinkReviewHTTPServer(s, svc)
			admin.RegisterEnterpriseFeishuHTTPServer(s, svc)
			admin.RegisterEnterprisePasswordHTTPServer(s, svc)
			// 管理员查看和撤销别人的 AI 接入，与用户管理同一个范围。
			admin.RegisterEnterpriseAgentAccessHTTPServer(s, svc)
			admin.RegisterEnterpriseOrgHTTPServer(s, svc)
			admin.RegisterEnterpriseAccessHTTPServer(s, svc)
			admin.RegisterGrantHoldReviewHTTPServer(s, svc)
			admin.RegisterEnterpriseWorkflowHTTPServer(s, svc)
		}
	}
}

// directoryOnly 隔离实例仅开放通用管理和基础登录，不公开旧 HR 操作。
func directoryOnly(next stdhttp.Handler) stdhttp.Handler {
	limited := limit(next)
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		if strings.HasPrefix(r.URL.Path, "/admin/v1/hcm/") || path.Clean(r.URL.Path) != r.URL.Path {
			// 拒绝非规范人事路径时仍经过相同的安全追踪，不调用实际路由。
			if isPersonnelHTTP(r) {
				w.Header().Set("Cache-Control", "no-store")
				servePersonnelHTTP(w, r, stdhttp.HandlerFunc(rejectDirectoryPath))
			} else {
				rejectDirectoryPath(w, r)
			}
			return
		}
		limited.ServeHTTP(w, r)
	})
}

// 限制消息体，禁止缓存身份与权限；人事链路另走受控追踪外层。
func limit(next stdhttp.Handler) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if isPersonnelHTTP(r) {
			servePersonnelHTTP(w, r, next)
			return
		}
		// 其他路由保留原有限流和日志行为。
		if !limitPersonnelBody(w, r) {
			return
		}
		// 健康检查每隔几秒一次，不写访问日志。
		if !isHealthRequest(r) {
			log.Printf("PLAT %s bytes=%d", r.Method, r.ContentLength)
		}
		next.ServeHTTP(w, r)
	})
}

// rejectDirectoryPath 保留目录隔离模式原有的固定拒绝原因。
func rejectDirectoryPath(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(stdhttp.StatusNotFound)
	_, _ = w.Write([]byte(`{"code":404,"reason":"NOT_AVAILABLE"}`))
}
