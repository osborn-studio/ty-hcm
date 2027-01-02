// 改密码、发凭据和用凭据的业务记录。只写账号编号和到期时间，不写密码、凭据、摘要和登录名。
package passwords

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// 业务记录的动作名，长期保留，不能改名。
const (
	ActionChange = "PASSWORD_CHANGE"      // 本人改密码。
	ActionIssue  = "PASSWORD_RESET_ISSUE" // 管理员发凭据。
	ActionUse    = "PASSWORD_RESET_USE"   // 本人用凭据设新密码。
)

// Actor 办理人。
type Actor struct {
	UserID   uint32 // 登录账号。
	MemberID uint32 // 企业成员。
	Epoch    int64  // 账号代次。
}

// key 与其他业务记录的办理人写法一致。
func (a Actor) key() string { return fmt.Sprintf("%d/%d/%d", a.UserID, a.MemberID, a.Epoch) }

// detail 业务记录正文。发和用写同一个到期时间，可以对上是哪一张凭据。
type detail struct {
	UserID    uint32 `json:"userId"`              // 密码属于哪个账号。
	ExpiresAt string `json:"expiresAt,omitempty"` // 凭据到期时间。
}

// entry 待写入的一条业务记录。
type entry struct {
	action string // 动作名。
	tenant uint32 // 企业。
	book   int64  // 管理员当时所在账套，本人办理时为零。
	who    Actor  // 办理人。
	detail detail // 正文。
}

// object 记录的对象。不使用账号目录的前缀，避免被当成账号归属的依据。
func (e entry) object() string { return fmt.Sprintf("password:%d", e.detail.UserID) }

// write 写命令和事件，与改口令在同一事务，任何一条失败都整体撤销。
func write(ctx context.Context, tx *ent.Tx, e entry) error {
	raw, err := json.Marshal(e.detail)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	command := tx.HcmCommand.Create().SetTenantID(int64(e.tenant)).SetActorKey(e.who.key()).SetActionCode(e.action).
		SetObjectKey(e.object()).SetRequestKey(rand.Text()).SetRequestDigest(hex.EncodeToString(sum[:])).SetTraceID(rand.Text()).
		SetOutcome("COMPLETED").SetResultRef(e.object())
	// 本人办理不属于任何账套。
	if e.book > 0 {
		command.SetBookID(e.book)
	}
	cmd, err := command.Save(ctx)
	if err != nil {
		return err
	}
	return tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetNillableBookID(cmd.BookID).SetCommandID(cmd.ID).SetTraceID(cmd.TraceID).
		SetActorKey(cmd.ActorKey).SetEventCode(cmd.ActionCode).SetObjectKey(cmd.ObjectKey).SetOutcome(cmd.Outcome).SetDetails(raw).Exec(ctx)
}
