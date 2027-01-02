// AI 接入的网页接口：看短码、允许或拒绝、本人清单和撤销。只认网页登录，令牌调不了。
// 短码、令牌和电脑名字都不进日志，只记动作、结果和耗时。
package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	kerr "github.com/go-kratos/kratos/v2/errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accountdirectory"
	"go-wind-admin/app/admin/service/internal/agenttoken"
	"go-wind-admin/app/admin/service/internal/roles"
)

// agentRefusals 网页接口的失败原因，照接口约定第 3.6 节。
var agentRefusals = []feishuRefusal{
	{agenttoken.ErrCode, 404, "AGENT_CODE_INVALID", "短码不对或已过期"},
	{agenttoken.ErrDisabled, 503, "AGENT_DISABLED", "AI 接入没有开启"},
	{agenttoken.ErrEntryOnly, 403, "AGENT_ENTRY_ONLY", "正式入职以后才能使用"},
	{agenttoken.ErrScopes, 409, "AGENT_SCOPE_CHANGED", "所选的范围或账套已经没有权限，请重新选择"},
	{agenttoken.ErrLimit, 409, "AGENT_TOKEN_LIMIT", "已经有 5 个有效的登录，请先撤销一个"},
	{agenttoken.ErrMissing, 404, "AGENT_TOKEN_NOT_FOUND", "没有找到这个登录"},
	{agenttoken.ErrReason, 400, "AGENT_REASON_REQUIRED", "请填写撤销原因，最多 500 字"},
	{agenttoken.ErrInvalid, 400, "AGENT_INVALID", "提交的内容不完整，请重新选择"},
	{agenttoken.ErrConflict, 409, "AGENT_REQUEST_CONFLICT", "这次提交的内容变了，请刷新后再试"},
	// 以下沿用用户管理现有的说法。
	{roles.ErrForbidden, 403, "ACCOUNT_FORBIDDEN", "当前无用户管理权限"},
	{accountdirectory.ErrInvalid, 400, "AGENT_INVALID", "提交的内容不完整，请重新选择"},
	{accountdirectory.ErrNotFound, 404, "ACCOUNT_NOT_FOUND", "账号不存在或不可访问"},
}

// OpenAgentAccess 用平台同一份登录和数据源装配 AI 接入，要在数据源设好以后调用。
func (s *Platform) OpenAgentAccess(in agenttoken.Setup) {
	s.Agent = agenttoken.New(s.Database, s.auth, in)
}

// agentFailure 换成对外错误和日志里的原因。没有列出的按平台原有分类处理，日志只写类型。
func agentFailure(ctx context.Context, err error) (error, string) {
	var limited *agenttoken.LimitedError
	if errors.As(err, &limited) {
		retryAfter(ctx, limited.Wait)
		return kerr.New(429, "AGENT_CODE_LIMITED", "短码输错太多次，请稍后再试"), limited.Error()
	}
	for _, row := range agentRefusals {
		if errors.Is(err, row.cause) {
			return kerr.New(row.status, row.reason, row.message), row.cause.Error()
		}
	}
	return failure(err), fmt.Sprintf("%T", err)
}

// runAgent 六个接口的共同外层。没有装配时按没有开启回答。
func runAgent[T any](ctx context.Context, s *Platform, action string, run func() (*T, error)) (*T, error) {
	settle := func(err error) (error, string) { return agentFailure(ctx, err) }
	return runWeb(webCall{name: "AGENT_WEB", broken: "AGENT_PANIC", action: action, settle: settle}, func() (*T, error) {
		// 没有装配时不进入办理，直接按没有开启回答。
		if s.Agent == nil {
			return nil, agenttoken.ErrDisabled
		}
		return run()
	})
}

// webTime 网页接口的时间统一写 UTC。
func webTime(at time.Time) string { return at.UTC().Format(time.RFC3339) }

// ReadAgentLogin 按短码看是哪台电脑，以及本人现在能允许哪几项。
func (s *Platform) ReadAgentLogin(ctx context.Context, in *api.AgentLoginQuery) (*api.AgentLoginView, error) {
	return runAgent(ctx, s, "view", func() (*api.AgentLoginView, error) {
		got, err := s.Agent.View(ctx, token(ctx), in.GetUserCode())
		if err != nil {
			return nil, err
		}
		out := &api.AgentLoginView{DeviceName: got.Device, Channel: got.Channel, StartedAt: webTime(got.Started), ExpiresAt: webTime(got.Expires), Profile: got.Profile}
		for _, b := range got.Books {
			out.Books = append(out.Books, &api.AgentBookChoice{BookId: strconv.FormatInt(b.ID, 10), Name: b.Name, Scopes: b.Scopes})
		}
		return out, nil
	})
}

// DecideAgentLogin 本人允许或拒绝。令牌在命令行来取时才生成，这里不返回。
func (s *Platform) DecideAgentLogin(ctx context.Context, in *api.AgentLoginDecision) (*api.AgentLoginOutcome, error) {
	return runAgent(ctx, s, "decide", func() (*api.AgentLoginOutcome, error) {
		got, err := s.Agent.Decide(ctx, token(ctx), agenttoken.Choice{Code: in.GetUserCode(), Decision: in.GetDecision(), Scopes: in.GetScopes(),
			Days: in.GetDays(), BookID: number(in.GetBookId()), Request: in.GetRequestKey()})
		return &api.AgentLoginOutcome{Decision: got}, err
	})
}

// number 页面把编号写成文字。写法不对的当作零，由业务一侧按不合规处理。
func number(text string) int64 {
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// ListAgentTokens 本人已登录的电脑。总开关关闭时照常可看。
func (s *Platform) ListAgentTokens(ctx context.Context, _ *api.Empty) (*api.AgentTokenList, error) {
	return runAgent(ctx, s, "list", func() (*api.AgentTokenList, error) { return s.ownAgentTokens(ctx) })
}

// RemoveAgentToken 本人撤销，返回撤销后的清单。
func (s *Platform) RemoveAgentToken(ctx context.Context, in *api.AgentTokenRemoval) (*api.AgentTokenList, error) {
	return runAgent(ctx, s, "revoke", func() (*api.AgentTokenList, error) {
		if err := s.Agent.RemoveMine(ctx, token(ctx), number(in.GetId()), in.GetRequestKey()); err != nil {
			return nil, err
		}
		return s.ownAgentTokens(ctx)
	})
}

// ownAgentTokens 本人的清单。
func (s *Platform) ownAgentTokens(ctx context.Context) (*api.AgentTokenList, error) {
	rows, err := s.Agent.Mine(ctx, token(ctx))
	return s.agentTokens(rows), err
}

// agentTokens 换成对外的清单，不含令牌、摘要和开头几位。
func (s *Platform) agentTokens(rows []agenttoken.Item) *api.AgentTokenList {
	out := &api.AgentTokenList{Enabled: s.Agent.Enabled()}
	for _, row := range rows {
		one := &api.AgentTokenItem{Id: strconv.FormatInt(row.ID, 10), DeviceName: row.Device, Channel: row.Channel, Scopes: row.Scopes, Book: row.Book,
			CreatedAt: webTime(row.Created), ExpiresAt: webTime(row.Expires), Status: row.Status}
		if row.Used != nil {
			one.LastUsedAt = webTime(*row.Used)
		}
		out.Items = append(out.Items, one)
	}
	return out
}
