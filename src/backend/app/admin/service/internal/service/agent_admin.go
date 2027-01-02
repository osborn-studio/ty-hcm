// 用户管理中的 AI 工具登录：查看和撤销。沿用用户管理现有权限，不能替人允许或签发。
package service

import (
	"context"
	"strings"
	"unicode/utf8"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/agenttoken"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
)

// agentReasonLimit 撤销原因的最多字数。
const agentReasonLimit = 500

// ListUserAgentTokens 查看指定账号已登录的电脑。
func (s *Platform) ListUserAgentTokens(ctx context.Context, in *api.AgentTokenOwner) (*api.AgentTokenList, error) {
	return runAgent(ctx, s, "list-admin", func() (out *api.AgentTokenList, err error) {
		err = s.manageAgent(ctx, accountTarget{userID: in.GetUserId()}, func(ctx context.Context, tx *ent.Tx, a identity.Actor) error {
			rows, err := s.Agent.Of(ctx, tx, a.TenantID, in.GetUserId())
			out = s.agentTokens(rows)
			return err
		})
		return out, err
	})
}

// RevokeUserAgentToken 管理员填写原因后撤销，返回撤销后的清单。
func (s *Platform) RevokeUserAgentToken(ctx context.Context, in *api.AgentTokenRevocation) (*api.AgentTokenList, error) {
	return runAgent(ctx, s, "revoke-admin", func() (out *api.AgentTokenList, err error) {
		reason := strings.TrimSpace(in.GetReason())
		err = s.manageAgent(ctx, accountTarget{userID: in.GetUserId(), write: true}, func(ctx context.Context, tx *ent.Tx, a identity.Actor) error {
			// 先核权限再看内容，没有权限的人得到的总是无权限。
			if reason == "" || utf8.RuneCountInString(reason) > agentReasonLimit {
				return agenttoken.ErrReason
			}
			err := s.Agent.Remove(ctx, tx, agenttoken.Removal{Action: agenttoken.ActionRevokeAdmin, TenantID: a.TenantID, UserID: in.GetUserId(),
				ID: number(in.GetId()), BookID: a.BookID, Reason: reason, Request: in.GetRequestKey(),
				Who: agenttoken.Actor{UserID: a.UserID, MemberID: a.MembershipID, Epoch: a.Epoch}})
			if err != nil {
				return err
			}
			// 撤销和重读在同一事务，返回的就是撤销后的样子。
			rows, err := s.Agent.Of(ctx, tx, a.TenantID, in.GetUserId())
			out = s.agentTokens(rows)
			return err
		})
		return out, err
	})
}

// manageAgent 与用户管理相同的共同管理资格、目录权限和目标范围。
func (s *Platform) manageAgent(ctx context.Context, target accountTarget, run accountWork) error {
	m, err := s.accountManager(ctx)
	if err != nil {
		return err
	}
	return s.manageAccount(ctx, m, target, run)
}
