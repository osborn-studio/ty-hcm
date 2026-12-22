// 初始审计：初始事件与授权事实同事务写入，并推进企业配置版本。
package adminseed

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
)

// eventCode 初始审计事件类型。
const eventCode = "ADMIN_INITIALIZED"

// ref 审计摘要中对一行管理数据的引用。
type ref struct {
	ID      int64 `json:"id"`      // 行标识
	Version int64 `json:"version"` // 写入时的版本
}

// scopeRef 成员管理范围引用，附带范围类型和稳定键。
type scopeRef struct {
	ref
	Kind string `json:"kind"` // 范围类型
	Key  string `json:"key"`  // 稳定键
}

// audit 初始审计事件的受限摘要，不含账号明细、凭据或业务数据。
type audit struct {
	Evidence   string   `json:"evidence"`   // 批准依据
	BindingID  *int64   `json:"bindingId"`  // 当次人员关联，无绑定时为空
	Role       ref      `json:"role"`       // 管理员预设
	Grant      ref      `json:"grant"`      // 管理授权
	Assignment ref      `json:"assignment"` // 初始分配
	Scope      scopeRef `json:"scope"`      // 成员管理范围
}

// record 写入初始审计事件，并在同一事务把企业配置版本推进一次。
func (s *seeding) record(ctx context.Context) error {
	payload, err := json.Marshal(s.summary())
	// 摘要无法编码时不写事件。
	if err != nil {
		return err
	}
	if err = s.newEvent(ctx, payload); err != nil {
		return err
	}
	return s.tx.HcmTenantGuard.UpdateOneID(int64(s.in.TenantID)).AddVersion(1).Exec(ctx)
}

// summary 按本次写入的行生成受限摘要。
func (s *seeding) summary() audit {
	a, g, sc := s.assignment, s.grant, s.scope
	return audit{Evidence: s.in.Evidence, BindingID: a.BindingID,
		Role:       ref{ID: s.profile.ID, Version: s.profile.Version},
		Grant:      ref{ID: g.ID, Version: g.Version},
		Assignment: ref{ID: a.ID, Version: a.Version},
		Scope:      scopeRef{ref{ID: sc.ID, Version: sc.Version}, sc.ScopeKind, sc.ScopeKey}}
}

// newEvent 写入初始事件：记录实际操作者、证据摘要及企业配置的前后版本。
func (s *seeding) newEvent(ctx context.Context, payload []byte) error {
	id, version := s.book.ID, s.version
	code := eventCode
	if s.opener != nil {
		code = "BOOK_OPENED"
	}
	return s.tx.HcmEvent.Create().SetTenantID(int64(s.in.TenantID)).SetBookID(id).SetTraceID(rand.Text()).
		SetObjectKey(fmt.Sprintf("book:%d", id)).SetEventCode(code).
		SetActorKey(s.operatorKey()).SetPreviousVersion(version).SetNewVersion(version + 1).
		SetOutcome("COMPLETED").SetDetails(payload).Exec(ctx)
}

// actorKey 由账号、成员和身份代次组成操作者的稳定标识。
func actorKey(in Input, epoch int64) string {
	return fmt.Sprintf("%d/%d/%d", in.UserID, in.MembershipID, epoch)
}
