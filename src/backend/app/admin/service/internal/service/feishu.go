// 飞书登录对外接口。没有开启时全部拒绝，口令登录不受影响。
// 登录码、校验值、令牌、口令、姓名和飞书编号都不进日志，只记动作、结果、耗时和飞书错误码。
package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	kerr "github.com/go-kratos/kratos/v2/errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	// 以下为身份、绑定和用户管理的现有能力。
	"go-wind-admin/app/admin/service/internal/accountdirectory"
	"go-wind-admin/app/admin/service/internal/feishu"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// 飞书登录的三种结果，页面按它决定下一步。
const (
	feishuSignedIn = "SIGNED_IN"     // 已登录。
	feishuKept     = "KEPT"          // 当前登录就是本人，继续使用。
	feishuUnbound  = "BIND_REQUIRED" // 先绑定 HR 账号。
)

// 服务层自己的拒绝原因，文字即日志中的原因。
var (
	errFeishuOff     = errors.New("off")     // 没有开启或配置不全。
	errFeishuAccount = errors.New("account") // 已绑定的 HR 账号不能使用。
	errFeishuSecret  = errors.New("secret")  // 本人解绑时口令不对。
	errFeishuReason  = errors.New("reason")  // 管理员没有写原因或过长。
)

// feishuRefusal 一种拒绝对应的返回。
type feishuRefusal struct {
	cause   error  // 内部原因。
	status  int    // 状态码。
	reason  string // 稳定原因码，供页面判断。
	message string // 给本人看的文字。
}

// feishuRefusals 页面文字按设计第 4 节。连不上和应答异常对本人来说没有区别，日志里分开记。
var feishuRefusals = []feishuRefusal{
	{errFeishuOff, 403, "FEISHU_DISABLED", "飞书登录没有开启，请用账号口令登录"},
	{feishu.ErrInvalid, 400, "FEISHU_INVALID", "请求内容不完整，请重新打开"},
	{feishu.ErrFull, 503, "FEISHU_BUSY", "现在登录的人太多，请稍后再试，或用账号口令登录"},
	{feishu.ErrState, 403, "FEISHU_STATE_INVALID", "这次登录无法确认，请回到登录页重新开始"},
	{feishu.ErrProof, 403, "FEISHU_STATE_INVALID", "这次登录无法确认，请回到登录页重新开始"},
	{feishu.ErrCode, 403, "FEISHU_CODE_EXPIRED", "登录已过期，请重新打开"},
	// 以下是身份已经或无法由飞书确认时的拒绝。
	{feishu.ErrTenant, 403, "FEISHU_TENANT_MISMATCH", "这个应用只供本公司使用。请切换到公司的飞书账号"},
	{feishu.ErrAccess, 403, "FEISHU_NO_ACCESS", "你还没有使用这个应用的权限，请联系管理员"},
	{feishu.ErrSuspended, 403, "FEISHU_USER_SUSPENDED", "飞书账号现在不能使用，请联系管理员"},
	{errFeishuAccount, 403, "FEISHU_ACCOUNT_UNAVAILABLE", "这个账号现在不能使用，请联系 HR"},
	{feishu.ErrUnreachable, 503, "FEISHU_UNAVAILABLE", "暂时连不上飞书，请稍后再试，或用账号口令登录"},
	// 绑定和解绑的拒绝。口令核对通过以后才会说明占用情况。
	{feishu.ErrTicket, 403, "FEISHU_TICKET_INVALID", "绑定页已过期，请重新从飞书打开"},
	{feishu.ErrOccupied, 409, "FEISHU_ALREADY_BOUND", "这个飞书账号已经绑定了其他 HR 账号，请联系管理员"},
	{feishu.ErrLinked, 409, "FEISHU_ACCOUNT_BOUND", "这个 HR 账号已经绑定了其他飞书账号，请联系管理员"},
	{feishu.ErrUnlinked, 409, "FEISHU_NOT_BOUND", "这个账号没有绑定飞书"},
	{feishu.ErrChanged, 409, "FEISHU_LINK_CHANGED", "绑定已变化，请刷新后重新核对"},
	{errFeishuSecret, 403, "FEISHU_PASSWORD_WRONG", "口令不对，请重新输入"},
	// 用户管理的权限和输入。
	{errFeishuReason, 400, "FEISHU_REASON_REQUIRED", "请填写解绑原因，最多 500 字"},
	{roles.ErrForbidden, 403, "ACCOUNT_FORBIDDEN", "当前无用户管理权限"},
	{accountdirectory.ErrInvalid, 400, "FEISHU_INVALID", "请求内容不完整，请重新打开"},
	{accountdirectory.ErrNotFound, 404, "ACCOUNT_NOT_FOUND", "账号不存在或不可访问"},
	{feishu.ErrReply, 503, "FEISHU_UNAVAILABLE", "暂时连不上飞书，请稍后再试，或用账号口令登录"},
}

// feishuFailure 换成对外错误。没有列出的按平台原有分类处理。
func feishuFailure(err error) error {
	var miss *bindMiss
	if errors.As(err, &miss) {
		return miss.reply()
	}
	for _, row := range feishuRefusals {
		if errors.Is(err, row.cause) {
			return kerr.New(row.status, row.reason, row.message)
		}
	}
	return loginFailure(err)
}

// feishuCause 取可以写日志的原因。数据库等外部错误可能带内容，只记类型。
func feishuCause(err error) string {
	var call *feishu.CallError
	if errors.As(err, &call) {
		return call.Error()
	}
	// 口令不对时只写剩余次数。
	var miss *bindMiss
	if errors.As(err, &miss) {
		return miss.Error()
	}
	for _, row := range feishuRefusals {
		if errors.Is(err, row.cause) {
			return row.cause.Error()
		}
	}
	return fmt.Sprintf("%T", err)
}

// runFeishu 飞书接口的共同外层：先看开关，再执行，并写一行运行日志。
func runFeishu[T any](ctx context.Context, s *Platform, action string, run func() (T, error)) (T, error) {
	settle := func(err error) (error, string) { return feishuFailure(err), feishuCause(err) }
	return runWeb(webCall{name: "FEISHU", broken: "FEISHU_PANIC", action: action, settle: settle}, func() (T, error) {
		// 没有开启时直接拒绝，不占来源次数。
		if s.Feishu == nil {
			return *new(T), errFeishuOff
		}
		return run()
	})
}

// openFeishu 免登录或要核对口令的接口，先与口令登录共用同一来源合计。
func openFeishu[T any](ctx context.Context, s *Platform, action string, run func() (T, error)) (T, error) {
	return runFeishu(ctx, s, action, func() (T, error) {
		if err := s.visit(ctx, errLoginSource); err != nil {
			return *new(T), err
		}
		return run()
	})
}

// ReadFeishuStatus 返回是否开启。关闭和配置不全对外相同，缺项只在启动日志里说明。
func (s *Platform) ReadFeishuStatus(context.Context, *api.Empty) (*api.FeishuStatusReply, error) {
	if s.Feishu == nil {
		return &api.FeishuStatusReply{}, nil
	}
	return &api.FeishuStatusReply{Enabled: true, AppId: s.Feishu.AppID()}, nil
}

// BeginFeishu 发出一次性校验值，浏览器方式同时返回授权地址。
func (s *Platform) BeginFeishu(ctx context.Context, in *api.FeishuBeginRequest) (*api.FeishuBeginReply, error) {
	return openFeishu(ctx, s, "begin", func() (*api.FeishuBeginReply, error) {
		got, err := s.Feishu.Begin(in.GetMode(), in.GetCodeChallenge())
		if err != nil {
			return nil, err
		}
		return &api.FeishuBeginReply{State: got.State, AuthorizeUrl: got.AuthorizeURL, ExpiresIn: int64(got.Life / time.Second)}, nil
	})
}

// LoginFeishu 先核对校验值，再向飞书核实本人，最后按绑定登录。校验值不对时不请求飞书。
func (s *Platform) LoginFeishu(ctx context.Context, in *api.FeishuLoginRequest) (*api.FeishuLoginReply, error) {
	return openFeishu(ctx, s, "login", func() (*api.FeishuLoginReply, error) {
		// 先挡住空值和超长内容，不消耗校验值。
		if in.GetCode() == "" || len(in.GetCode()) > 1024 || len(in.GetCodeVerifier()) > 128 {
			return nil, feishu.ErrInvalid
		}
		if err := s.Feishu.Confirm(in.GetState(), in.GetCodeVerifier()); err != nil {
			return nil, err
		}
		person, err := s.Feishu.Identify(ctx, feishu.Grant{Code: in.GetCode(), Verifier: in.GetCodeVerifier()})
		// 企业不符要留业务记录，只写企业编号摘要。
		if errors.Is(err, feishu.ErrTenant) {
			s.refuseFeishu(ctx, feishu.Refusal{Action: feishu.ActionLoginRefuse, Reason: feishu.ReasonTenant, External: person.TenantKey})
		}
		// 身份没有得到确认时不查绑定。
		if err != nil {
			return nil, err
		}
		return s.enterFeishu(ctx, person)
	})
}

// enterFeishu 按已确认的飞书编号找绑定：没有就去绑定页，本人已登录就沿用，否则签发。
func (s *Platform) enterFeishu(ctx context.Context, p feishu.Person) (*api.FeishuLoginReply, error) {
	link, found, err := s.Feishu.Links.Find(ctx, p.OpenID)
	// 数据库故障不能当作没有绑定。
	if err != nil {
		return nil, err
	}
	if !found {
		return s.feishuPage(p)
	}
	if s.holdsFeishu(ctx, link) {
		return &api.FeishuLoginReply{Outcome: feishuKept}, nil
	}
	return s.signInFeishu(ctx, link)
}

// holdsFeishu 当前令牌仍有效并且就是绑定的账号。同一人重复打开时不换令牌，其他标签页不会被退出。
func (s *Platform) holdsFeishu(ctx context.Context, link feishu.Link) bool {
	held := token(ctx)
	if held == "" {
		return false
	}
	h, err := s.auth.Holder(ctx, held)
	return err == nil && h.UserID == link.UserID && h.TenantID == s.Feishu.TenantID()
}

// signInFeishu 账号停用、离职、没有口令记录或企业停用时不签发。
func (s *Platform) signInFeishu(ctx context.Context, link feishu.Link) (*api.FeishuLoginReply, error) {
	got, err := s.auth.LoginFeishu(ctx, s.Feishu.TenantID(), link.ID)
	if errors.Is(err, identity.ErrUnauthenticated) {
		s.refuseFeishu(ctx, feishu.Refusal{Action: feishu.ActionLoginRefuse, Reason: feishu.ReasonAccount, UserID: link.UserID})
		return nil, errFeishuAccount
	}
	// 其余失败是依赖故障，不说成账号停用。
	if err != nil {
		return nil, err
	}
	out, _ := reply(got, nil)
	return &api.FeishuLoginReply{Outcome: feishuSignedIn, Tokens: out}, nil
}

// feishuPage 发出绑定页凭据。没有账号和没有绑定返回相同，姓名只回给本人看。
func (s *Platform) feishuPage(p feishu.Person) (*api.FeishuLoginReply, error) {
	page, err := s.Feishu.Page(p.OpenID)
	if err != nil {
		return nil, err
	}
	return &api.FeishuLoginReply{Outcome: feishuUnbound, BindPage: &api.FeishuBindPage{Ticket: page.Ticket, DisplayName: p.Name,
		ExpiresIn: int64(page.Life / time.Second), Attempts: uint32(page.Left)}}, nil
}

// refuseFeishu 写拒绝记录。写不进去仍然拒绝，只在运行日志里说明；本人关掉页面也要写完。
func (s *Platform) refuseFeishu(ctx context.Context, r feishu.Refusal) {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	if err := s.Feishu.Links.Refuse(ctx, r); err != nil {
		log.Printf("FEISHU_RECORD_FAILED action=%s reason=%s type=%T", r.Action, r.Reason, err)
	}
}
