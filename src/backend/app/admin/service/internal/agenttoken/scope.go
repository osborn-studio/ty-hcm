// 本人现在能读哪几项。全部调用网页在用的判断，这里只做组合。
package agenttoken

import (
	"context"
	"errors"
	"slices"

	"go-wind-admin/app/admin/service/internal/agentaccess"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
)

// profileScope 本人资料，四项里只有它不看账套。
const profileScope = string(agentaccess.ProfileSelf)

// scopeOrder 四项的固定次序，保存和返回都按它排。
var scopeOrder = []string{profileScope, string(agentaccess.TodoSelf), string(agentaccess.OrgRead), string(agentaccess.PositionRead)}

// sortScopes 只接受四项里的，不能为空，也不能重复。
func sortScopes(in []string) ([]string, error) {
	out := make([]string, 0, len(scopeOrder))
	for _, one := range scopeOrder {
		if slices.Contains(in, one) {
			out = append(out, one)
		}
	}
	if len(out) == 0 || len(out) != len(in) {
		return nil, ErrInvalid
	}
	return out, nil
}

// needsBook 除本人资料外都要选定账套。
func needsBook(scopes []string) bool {
	return slices.ContainsFunc(scopes, func(one string) bool { return one != profileScope })
}

// readable 已进入账套的人现在能读哪几项。能进账套就能看自己的待办，组织和岗位看目录权限。
func readable(ctx context.Context, db *ent.Client, a identity.Actor) ([]string, error) {
	out := []string{string(agentaccess.TodoSelf)}
	codes, err := directory.Codes(ctx, db, a)
	// 组织还没有启用或没有目录权限，只是少两项，不算出错。
	if errors.Is(err, directory.ErrForbidden) || errors.Is(err, directory.ErrConflict) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if directory.Allowed(codes, "org", false) {
		out = append(out, string(agentaccess.OrgRead))
	}
	if directory.Allowed(codes, "position", false) {
		out = append(out, string(agentaccess.PositionRead))
	}
	return out, nil
}

// formal 入职专用账号要有在职工作才能使用，其他账号不受影响。
func formal(ctx context.Context, db *ent.Client, h identity.AgentHolder) error {
	if !h.Profile.Dedicated {
		return nil
	}
	ok, err := directory.HasActiveJob(ctx, db, h.Profile)
	if err == nil && !ok {
		return ErrEntryOnly
	}
	return err
}

// permit 核对所选的范围和账套本人现在都有。决定时和取回时用同一段。
func permit(ctx context.Context, db *ent.Client, h identity.AgentHolder, g grant) error {
	// 没有企业成员的账号什么都不能选。
	if h.Key.MemberID == 0 {
		return ErrScopes
	}
	if !needsBook(g.scopes) {
		return nil
	}
	_, have, err := enter(ctx, db, h, g.book)
	if err != nil {
		return err
	}
	// 本人资料不看账套，其余每一项都要有。
	for _, one := range g.scopes {
		if one != profileScope && !slices.Contains(have, one) {
			return ErrScopes
		}
	}
	return nil
}

// enter 进入账套并取得本人现在能读的几项。进不去时说明范围已经没有。
func enter(ctx context.Context, db *ent.Client, h identity.AgentHolder, book int64) (identity.Actor, []string, error) {
	a, err := h.Enter(ctx, book)
	if errors.Is(err, identity.ErrBookForbidden) {
		return identity.Actor{}, nil, ErrScopes
	}
	if err != nil {
		return identity.Actor{}, nil, err
	}
	have, err := readable(ctx, db, a)
	return a, have, err
}
