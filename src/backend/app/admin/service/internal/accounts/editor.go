// 组合申请复用既有账号收回、会话失效、首次关联和审计流程。
package accounts

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// ApplyEditor 在已核准的外层事务内执行身份部分，不另行签发票据或推进企业版本。
func ApplyEditor(ctx context.Context, e roles.Editor, c Change, created bool) (Impact, string, error) {
	if !c.valid(false) || !e.Actor.RequireShared || e.Digest == "" {
		return Impact{}, "", ErrInvalid
	}
	person, err := resolvePerson(e.Actor, c.PersonKey)
	if err != nil {
		return Impact{}, "", err
	}
	p := pending{Actor: e.Actor, Input: c, Person: person, Created: created}
	x := session{ctx: ctx, tx: e.Tx, actor: e.Actor, snapshot: e.AccountSnapshot}
	if err = x.inspect(&p); err != nil {
		return Impact{}, "", translate(err)
	}
	// 新建时由事务分配的成员号不能用于比较两次独立试算。
	proof, err := p.editorProof(created)
	if err != nil {
		return Impact{}, "", err
	}
	confirm := Confirm{ID: c.ID, Action: c.Action, RequestKey: c.RequestKey, Ticket: e.Digest}
	_, err = x.writeChange(p, confirm)
	return p.View, proof, translate(err)
}

// editorProof 保留可见影响和核准证据，避免仅按人员键判断目录未变。
func (p pending) editorProof(created bool) (string, error) {
	if created {
		p.Member = 0
	}
	raw, err := json.Marshal([]any{p.View, p.Person, p.Member, p.Binding, p.Admin, p.ManagerVersion, p.Coverage})
	return fmt.Sprintf("%x", sha256.Sum256(raw)), err
}

// Result 两个入口复用同一影响映射，组合办理不产生独立票据。
func (v Impact) Result(ticket string) *api.AccountImpact {
	return &api.AccountImpact{Ticket: ticket, GuardVersion: v.GuardVersion, Action: v.Action, Username: v.Username,
		Realname: v.Realname, Status: v.Status, PreviousPerson: v.PreviousPerson, NextPerson: v.NextPerson,
		NextName: v.NextName, Assignments: v.Assignments, Delegations: v.Delegations, InvalidateSessions: v.InvalidateSessions, PreservesAdmin: v.PreservesAdmin}
}

// stamp 使用带偏移的统一时间格式，不把空期限转成当前时间。
func stamp(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// View 不暴露成员内码、口令和核验来源。
func View(r Row) *api.Account {
	return &api.Account{Id: r.ID, Username: r.Username, Realname: r.Realname, Status: r.Status, Roles: r.Roles,
		Version: r.Epoch, PersonKey: r.PersonKey, StartAt: stamp(r.StartAt), EndAt: stamp(r.EndAt), BoundAt: stamp(r.BoundAt),
		Assignments: r.Assignments}
}
