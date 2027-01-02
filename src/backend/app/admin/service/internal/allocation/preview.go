// 确认只接收原操作标识及短期随机票据，不接受第二份可变数据。
package allocation

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
	"time"
)

// draft 冻结操作者、目录、变更前条件及预览输入。
type draft struct {
	actor    roles.Actor          // 账号及身份代次
	input    *api.AllocationInput // 提交的意图副本
	snapshot [32]byte             // 已展示事实的摘要
	expires  time.Time            // 票据失效时刻
}

// signature 不包含动态的取时时刻，物理分配、来源和原授权变化须重做预览。
func (x *operation) signature() ([32]byte, error) {
	raw, err := json.Marshal([]any{x.catalog, x.view, x.target.MembershipID, x.target.BindingID, x.target.Epoch,
		x.target.PersonKey, x.target.EndAt, x.zone.String(), x.before, x.after, x.scopes})
	return sha256.Sum256(raw), err
}

// inspect 分配和撤销都由独立管理人办理，避免同一自然人移除自己角色中的拒绝项。
func (x *operation) inspect(in *api.AllocationInput) error {
	if x.guard != in.GuardVersion || x.catalog.Version != in.SourceVersion {
		return roles.ErrConflict
	}
	if err := x.load(in.RoleId, in.UserId); err != nil {
		return err
	}
	if in.UserId != 0 && (x.actor.UserID == in.UserId || x.target.PersonKey == x.catalog.ManagerKey(x.actor.UserID)) {
		return roles.ErrForbidden
	}
	return x.prepare(in)
}

// Preview 只读业务表，并冻结本轮授权依据。
func (s *Store) Preview(ctx context.Context, a roles.Actor, in *api.AllocationInput) (*api.AllocationImpact, error) {
	if err := validate(in); err != nil {
		return nil, err
	}
	p := draft{actor: a, input: proto.Clone(in).(*api.AllocationInput)}
	var out *api.AllocationImpact
	err := s.within(ctx, a, roles.AccountOperation{}, func(x *operation) error {
		if err := x.inspect(in); err != nil {
			return err
		}
		var err error
		if p.snapshot, err = x.signature(); err == nil {
			out, err = x.forecast(in)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	out.Ticket, err = s.keep(p)
	return out, err
}

// impact 角色上限与成员调整分开计算，立即生效以确认时刻为准。
func (x *operation) impact(in *api.AllocationInput) *api.AllocationImpact {
	v := x.view
	if in.UserId != 0 {
		v.Members = 1
	}
	return &api.AllocationImpact{GuardVersion: x.guard, Before: x.before, After: x.after,
		Members: v.Members, Rules: v.Rules, Tasks: v.Tasks, RoleName: v.RoleName, From: in.From, Until: in.Until}
}

// keep 未确认的票据自动过期，限制进程内缓存。
func (s *Store) keep(p draft) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, v := range s.drafts {
		if !v.expires.After(now) {
			delete(s.drafts, k)
		}
	}
	if len(s.drafts) >= 2048 {
		return "", roles.ErrConflict
	}
	token := rand.Text()
	p.expires = now.Add(10 * time.Minute)
	s.drafts[sha256.Sum256([]byte(token))] = p
	return token, nil
}

// match 用原始操作的每个标识逐项验证。
func (p draft) match(x *operation, c *api.AllocationConfirm) bool {
	i := p.input
	return i != nil && p.actor == x.actor && p.expires.After(x.now) && i.RoleId == c.RoleId && i.UserId == c.UserId && i.Action == c.Action && i.RequestKey == c.RequestKey
}
