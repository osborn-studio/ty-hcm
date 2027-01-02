// 签发和撤销的业务记录。只写令牌编号、账号、范围和期限，不写令牌、摘要、短码和电脑名字。
package agenttoken

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
)

// 业务记录的动作名，长期保留，不能改名。
const (
	ActionIssue       = "AGENT_TOKEN_ISSUE"        // 本人允许后签发。
	ActionRevokeSelf  = "AGENT_TOKEN_REVOKE_SELF"  // 本人撤销。
	ActionRevokeAdmin = "AGENT_TOKEN_REVOKE_ADMIN" // 管理员撤销。
)

// Actor 办理人。
type Actor struct {
	UserID   uint32 // 登录账号
	MemberID uint32 // 企业成员
	Epoch    int64  // 账号代次
}

// key 与其他业务记录的办理人写法一致。
func (a Actor) key() string { return fmt.Sprintf("%d/%d/%d", a.UserID, a.MemberID, a.Epoch) }

// detail 业务记录正文。
type detail struct {
	TokenID   int64    `json:"tokenId"`             // 令牌编号
	UserID    int64    `json:"userId"`              // 令牌属于哪个账号
	Channel   string   `json:"channel,omitempty"`   // 签发时的来源
	Scopes    []string `json:"scopes,omitempty"`    // 签发时的范围
	BookID    *int64   `json:"bookId,omitempty"`    // 签发时的账套
	ExpiresAt string   `json:"expiresAt,omitempty"` // 签发时的期限
	Reason    string   `json:"reason,omitempty"`    // 管理员填写的撤销原因
}

// entry 待写入的一条业务记录。
type entry struct {
	tenant  int64  // 企业
	book    *int64 // 所在账套，没有时为空
	who     Actor  // 办理人
	action  string // 动作名
	request string // 防重复的编号，签发时随机生成
	detail  detail // 正文
}

// object 业务记录的对象，只带令牌编号。
func object(id int64) string { return fmt.Sprintf("agent-token:%d", id) }

// write 命令和事件与令牌的改动同一事务，任何一条失败都整体撤销。
func write(ctx context.Context, tx *ent.Tx, e entry) error {
	raw, err := json.Marshal(e.detail)
	if err != nil {
		return err
	}
	cmd, err := tx.HcmCommand.Create().SetTenantID(e.tenant).SetNillableBookID(e.book).SetActorKey(e.who.key()).SetActionCode(e.action).
		SetObjectKey(object(e.detail.TokenID)).SetRequestKey(e.request).SetRequestDigest(digest(string(raw))).SetTraceID(rand.Text()).
		SetOutcome("COMPLETED").SetResultRef(object(e.detail.TokenID)).Save(ctx)
	if err != nil {
		return err
	}
	return tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetNillableBookID(cmd.BookID).SetCommandID(cmd.ID).SetTraceID(cmd.TraceID).
		SetActorKey(cmd.ActorKey).SetEventCode(cmd.ActionCode).SetObjectKey(cmd.ObjectKey).SetOutcome(cmd.Outcome).SetDetails(raw).Exec(ctx)
}

// issued 签发记录的正文。
func issued(row *ent.HcmAgentToken) detail {
	return detail{TokenID: row.ID, UserID: row.UserID, Channel: row.Channel, Scopes: row.Scopes, BookID: row.BookID,
		ExpiresAt: row.ExpiresAt.UTC().Format(time.RFC3339)}
}

// repeated 同一个人用过这个编号时，内容相同算重复提交，不同则拒绝。
func repeated(ctx context.Context, tx *ent.Tx, e entry) (bool, error) {
	raw, err := json.Marshal(e.detail)
	if err != nil {
		return false, err
	}
	old, err := tx.HcmCommand.Query().Where(hcmcommand.TenantID(e.tenant), hcmcommand.ActorKey(e.who.key()),
		hcmcommand.ActionCode(e.action), hcmcommand.RequestKey(e.request)).Limit(1).All(ctx)
	if err != nil || len(old) == 0 {
		return false, err
	}
	// 编号相同但内容不同，不能当成重复。
	if old[0].RequestDigest != digest(string(raw)) {
		return false, ErrConflict
	}
	return true, nil
}
