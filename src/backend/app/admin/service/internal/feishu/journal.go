// 绑定、解绑和拒绝的业务记录。只写账号、绑定编号和摘要，不写飞书编号原文、姓名和登录名。
package feishu

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// 业务记录的动作名，长期保留，不能改名。
const (
	ActionBind        = "FEISHU_BIND"          // 首次绑定。
	ActionUnbindSelf  = "FEISHU_UNBIND_SELF"   // 本人解绑。
	ActionUnbindAdmin = "FEISHU_UNBIND_ADMIN"  // 管理员解绑。
	ActionBindRefused = "FEISHU_BIND_REFUSED"  // 拒绝绑定。
	ActionLoginRefuse = "FEISHU_LOGIN_REFUSED" // 拒绝登录。
)

// 拒绝的原因类别。
const (
	ReasonPassword = "PASSWORD_LIMIT"      // 绑定页口令次数用完。
	ReasonOccupied = "FEISHU_OCCUPIED"     // 飞书编号已绑定其他账号。
	ReasonLinked   = "ACCOUNT_LINKED"      // 账号已绑定其他飞书编号。
	ReasonTenant   = "TENANT_MISMATCH"     // 飞书企业不符。
	ReasonAccount  = "ACCOUNT_UNAVAILABLE" // HR 账号不能使用。
)

// Actor 办理人。HR 账号没有得到确认时为零值。
type Actor struct {
	UserID   uint32 // 登录账号。
	MemberID uint32 // 企业成员。
	Epoch    int64  // 账号代次。
}

// key 与其他业务记录的办理人写法一致，没有确认账号的访客单独标明。
func (a Actor) key() string {
	if a.UserID == 0 {
		return "feishu:visitor"
	}
	return fmt.Sprintf("%d/%d/%d", a.UserID, a.MemberID, a.Epoch)
}

// detail 业务记录正文。外部编号一律写摘要。
type detail struct {
	UserID   uint32    `json:"userId,omitempty"`   // HR 账号。
	Links    []removed `json:"links,omitempty"`    // 涉及的绑定。
	External string    `json:"external,omitempty"` // 飞书编号或飞书企业编号的摘要。
	Reason   string    `json:"reason,omitempty"`   // 管理员填写的原因。
}

// removed 一条绑定的编号、平台和飞书编号摘要。
type removed struct {
	ID       uint32 `json:"id"`       // 绑定记录编号。
	Provider string `json:"provider"` // 平台标识。
	External string `json:"external"` // 飞书编号摘要。
}

// entry 待写入的一条业务记录。
type entry struct {
	action string // 动作名。
	object string // 对象。
	reason string // 拒绝类别，成功时为空。
	book   int64  // 管理员当时所在账套，本人办理时为零。
	who    Actor  // 办理人。
	detail detail // 正文。
}

// outcome 有拒绝类别即为拒绝。
func (e entry) outcome() string {
	if e.reason != "" {
		return "BLOCKED"
	}
	return "COMPLETED"
}

// write 写命令和事件。与绑定同一事务，任何一条失败都由调用方整体撤销。
func (s *Links) write(ctx context.Context, tx *ent.Tx, e entry) error {
	raw, err := json.Marshal(e.detail)
	if err != nil {
		return err
	}
	command := tx.HcmCommand.Create().SetTenantID(int64(s.tenant)).SetActorKey(e.who.key()).SetActionCode(e.action).
		SetObjectKey(e.object).SetRequestKey(rand.Text()).SetRequestDigest(Digest(string(raw))).SetTraceID(rand.Text()).
		SetOutcome(e.outcome()).SetResultRef(e.object)
	// 本人办理不属于任何账套。
	if e.book > 0 {
		command.SetBookID(e.book)
	}
	cmd, err := command.Save(ctx)
	if err != nil {
		return err
	}
	event := tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetNillableBookID(cmd.BookID).SetCommandID(cmd.ID).SetTraceID(cmd.TraceID).
		SetActorKey(cmd.ActorKey).SetEventCode(cmd.ActionCode).SetObjectKey(cmd.ObjectKey).SetOutcome(cmd.Outcome).SetDetails(raw)
	if e.reason != "" {
		event.SetReasonCode(e.reason)
	}
	return event.Exec(ctx)
}

// Refusal 一次需要留业务记录的拒绝。
type Refusal struct {
	Action   string // 动作名。
	Reason   string // 原因类别。
	UserID   uint32 // 涉及的 HR 账号，没有确认时为零。
	External string // 飞书编号或企业编号原文，只用来算摘要。
}

// object 有账号时按账号查，没有账号时按外部编号摘要查。
func (r Refusal) object() string {
	if r.UserID > 0 {
		return objectKey(r.UserID)
	}
	return "feishu-external:" + Digest(r.External)
}

// objectKey 绑定类记录的对象。不使用账号目录的前缀，避免被当成账号归属的依据。
func objectKey(userID uint32) string { return fmt.Sprintf("feishu:%d", userID) }

// Refuse 在独立事务内写拒绝记录。此时绑定事务已经撤销，不能写在原事务里。没有登录，办理人一律记为访客。
func (s *Links) Refuse(ctx context.Context, r Refusal) error {
	e := entry{action: r.Action, object: r.object(), reason: r.Reason, detail: detail{UserID: r.UserID}}
	// 没有外部编号时不写空摘要。
	if r.External != "" {
		e.detail.External = Digest(r.External)
	}
	ctx = viewer.NewSystemViewerContext(ctx)
	return roles.AttemptTransaction(ctx, s.db, func(tx *ent.Tx) error { return s.write(ctx, tx, e) }).Err
}
