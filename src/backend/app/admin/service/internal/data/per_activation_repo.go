// 当面激活以平台主凭据为唯一验真依据，事件表只存发行历史。
package data

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	event "go-wind-admin/app/admin/service/internal/data/ent/hcmperactivation"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	cred "go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"golang.org/x/crypto/bcrypt"
)

// Activation 由平台当面核实后在命令事务内提供，禁止从客户端直接反序列化。
type Activation struct {
	Tenant   uint32    // 企业
	User     uint32    // 本人账号
	Operator uint32    // 用户管理核实人，消费时须是本人
	Command  int64     // 操作命令
	Epoch    int64     // 发行代次
	Member   uint32    // 当前有效主成员
	Book     int64     // 本次待入职单所属账套
	Subject  string    // 核实的登记主体键
	Proof    string    // 核实依据
	At       time.Time // 锁内办理时间
	Expires  time.Time // 仅发行时取平台期限
}

// ActivationTicket 只通过平台当面交付，禁止记录或重放原文。
type ActivationTicket struct {
	Number int64  // 发行序号
	Token  string // 单次使用的随机票据
}

// ActivationUse 已经核验本人并由平台生成散列的消费请求。
type ActivationUse struct {
	Verified     Activation       // 本次核实
	Ticket       ActivationTicket // 本人持有票据
	Receipt      string           // 仅本人消费命令的完整请求摘要，不保留有效票据
	PasswordHash string           // 平台 BCrypt 散列
}

// activationLock 调用方事务内锁定的主凭据及有效关联。
type activationLock struct {
	Activation                          // 当前核实依据
	key        *ent.UserCredential      // 唯一未激活主凭据
	entries    []*ent.HcmPerEntryAccess // 本代有效入口
}

// valid 先校验可信平台上下文，避免空主体匹配。
func (a Activation) valid() bool {
	return a.Tenant > 0 && a.User > 0 && a.Operator > 0 && a.Command > 0 && a.Epoch > 0 && !a.At.IsZero() &&
		strings.TrimSpace(a.Subject) != "" && strings.TrimSpace(a.Proof) != ""
}

// lock 账号代次先于凭据和入口加锁，防止重发、消费及换绑互相穿透。
func (a Activation) lock(ctx context.Context, tx *ent.Tx) (activationLock, error) {
	l := activationLock{Activation: a}
	if tx == nil || !a.valid() {
		return l, accountwrite.ErrInvalid
	}
	// 锁定原代次后再核验平台主凭据。
	_, err := tx.HcmAccountEpoch.Query().Where(epoch.ID(int64(a.User)), epoch.Version(a.Epoch)).ForUpdate().Only(ctx)
	if err != nil {
		return l, err
	}
	l.key, err = a.pendingKey(ctx, tx)
	if err != nil {
		return l, err
	}
	l.entries, err = a.pendingEntries(ctx, tx)
	return l, err
}

// pendingKey 未激活主凭据还须对应待激活用户。
func (a Activation) pendingKey(ctx context.Context, tx *ent.Tx) (*ent.UserCredential, error) {
	u, err := tx.User.Query().Where(user.ID(a.User), user.TenantID(a.Tenant), user.StatusEQ(user.StatusPending), user.DeletedAtIsNil()).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	if u.Username == nil {
		return nil, accountwrite.ErrForbidden
	}
	return tx.UserCredential.Query().Where(cred.TenantID(a.Tenant), cred.UserID(a.User), cred.DeletedAtIsNil(), cred.IsPrimary(true),
		cred.Identifier(*u.Username), cred.IdentityTypeEQ(cred.IdentityTypeUsername), cred.CredentialTypeEQ(cred.CredentialTypePasswordHash),
		cred.StatusEQ(cred.StatusUnverified), cred.CredentialIsNil(), cred.ActivateTokenUsedAtIsNil()).ForUpdate().Only(ctx)
}

// IssueActivation 同事务撤旧、换序、写摘要，提交前不得交票。
func IssueActivation(ctx context.Context, tx *ent.Tx, a Activation) (ActivationTicket, error) {
	if !a.Expires.After(a.At) || a.Operator == a.User {
		return ActivationTicket{}, accountwrite.ErrForbidden
	}
	l, err := a.lock(ctx, tx)
	if err != nil {
		return ActivationTicket{}, err
	}
	return l.issue(ctx, tx)
}

// issue 重发绝不沿用上次序号。
func (l activationLock) issue(ctx context.Context, tx *ent.Tx) (ActivationTicket, error) {
	no, err := l.next(ctx, tx)
	if err != nil {
		return ActivationTicket{}, err
	}
	// 每次生成独立随机值，表内只保留摘要。
	token := rand.Text()
	err = tx.UserCredential.UpdateOne(l.key).SetIssueNo(no).SetIssueEpoch(l.Epoch).SetActivateTokenExpiresAt(l.Expires).
		SetActivateTokenHash(ticketDigest(token)).ClearResetTokenHash().ClearResetTokenExpiresAt().Exec(ctx)
	if err != nil {
		return ActivationTicket{}, err
	}
	if err = l.record(ctx, tx, no, "ISSUED"); err != nil {
		return ActivationTicket{}, err
	}
	return ActivationTicket{Number: no, Token: token}, nil
}

// next 旧票记撤销或到期，保持原始截止时间。
func (l activationLock) next(ctx context.Context, tx *ent.Tx) (int64, error) {
	k := l.key
	if k.IssueNo == nil {
		return 1, nil
	}
	if k.IssueEpoch == nil || k.ActivateTokenExpiresAt == nil {
		return 0, accountwrite.ErrConflict
	}
	l.Epoch, l.Expires = *k.IssueEpoch, *k.ActivateTokenExpiresAt
	kind := "REVOKED"
	// 截止时刻已不能消费。
	if !l.At.Before(l.Expires) {
		kind = "EXPIRED"
	}
	return *k.IssueNo + 1, l.record(ctx, tx, *k.IssueNo, kind)
}

// record 不在事件中存任何凭据。
func (l activationLock) record(ctx context.Context, tx *ent.Tx, no int64, kind string) error {
	return tx.HcmPerActivation.Create().SetTenantID(int64(l.Tenant)).SetUserID(int64(l.User)).SetCredentialID(int64(l.key.ID)).
		SetEpoch(l.Epoch).SetIssueNo(no).SetKind(kind).SetCommandID(l.Command).SetOperatorID(int64(l.Operator)).SetExpiresAt(l.Expires).Exec(ctx)
}

// ticketDigest 只保存高熵随机票据的不可逆摘要。
func ticketDigest(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

// ConsumeActivation 任何失败均由外层回滚整笔，不允许把重复使用当作重新设密。
func ConsumeActivation(ctx context.Context, tx *ent.Tx, use ActivationUse) error {
	a := use.Verified
	if a.Operator != a.User || len(use.PasswordHash) != 60 {
		return accountwrite.ErrForbidden
	}
	if _, err := bcrypt.Cost([]byte(use.PasswordHash)); err != nil {
		return accountwrite.ErrInvalid
	}
	l, err := a.lock(ctx, tx)
	if err != nil {
		return err
	}
	return l.consume(ctx, tx, use)
}

// consume 在锁内核实票据和完整代次。
func (l activationLock) consume(ctx context.Context, tx *ent.Tx, use ActivationUse) error {
	if !l.usable(use.Ticket) {
		return accountwrite.ErrForbidden
	}
	l.Expires = *l.key.ActivateTokenExpiresAt
	if err := l.enable(ctx, tx, use); err != nil {
		return err
	}
	if err := l.bind(ctx, tx); err != nil {
		return err
	}
	return l.record(ctx, tx, use.Ticket.Number, "USED")
}

// usable 有效期左闭右开，只有最新一期未消费票据可用。
func (l activationLock) usable(t ActivationTicket) bool {
	k := l.key
	return t.Number > 0 && t.Token != "" && k.IssueNo != nil && *k.IssueNo == t.Number && k.IssueEpoch != nil && *k.IssueEpoch == l.Epoch &&
		k.ActivateTokenExpiresAt != nil && l.At.Before(*k.ActivateTokenExpiresAt) && k.ActivateTokenHash != nil &&
		subtle.ConstantTimeCompare([]byte(*k.ActivateTokenHash), []byte(ticketDigest(t.Token))) == 1
}

// enable 启用账号并清除票据，旧密码找回路径不保留授权。
func (l activationLock) enable(ctx context.Context, tx *ent.Tx, use ActivationUse) error {
	update := tx.UserCredential.UpdateOne(l.key).Where(cred.ActivateTokenUsedAtIsNil(), cred.IssueNo(*l.key.IssueNo)).
		SetCredential(use.PasswordHash).SetStatus(cred.StatusEnabled).SetActivateTokenUsedAt(l.At).ClearActivateTokenHash().ClearResetTokenHash().ClearResetTokenExpiresAt()
	// 票据清空后只允许相同请求定位本人，不将令牌或密码写入回执。
	if use.Receipt != "" {
		extra, err := activationReceipt(l.key.ExtraInfo, use.Receipt)
		if err != nil {
			return err
		}
		update.SetExtraInfo(extra)
	}
	if err := update.Exec(ctx); err != nil {
		return err
	}
	return tx.User.UpdateOneID(l.User).Where(user.StatusEQ(user.StatusPending)).SetStatus(user.StatusNormal).Exec(ctx)
}

// ActivationUsed 已重新核本人的平台在响应丢失时只查询原指令，不返密、不写库。
func ActivationUsed(ctx context.Context, c *ent.Client, a Activation, no int64) (bool, error) {
	if c == nil || !a.valid() || a.Operator != a.User || no <= 0 {
		return false, accountwrite.ErrForbidden
	}
	return c.HcmPerActivation.Query().Where(event.TenantID(int64(a.Tenant)), event.UserID(int64(a.User)), event.CommandID(a.Command),
		event.Epoch(a.Epoch), event.IssueNo(no), event.Kind("USED")).Exist(ctx)
}

// activationReceipt 在锁内合并平台凭据扩展信息，只追加消费请求的不可逆回查标记。
func activationReceipt(old *string, digest string) (string, error) {
	fields := map[string]json.RawMessage{}
	if old != nil && (json.Unmarshal([]byte(*old), &fields) != nil || fields == nil) {
		return "", accountwrite.ErrConflict
	}
	// 与命令摘要分域，标记不能用于重新设密。
	marker, err := json.Marshal(receiptMarker(digest))
	if err != nil {
		return "", err
	}
	fields[receiptKey] = marker
	raw, err := json.Marshal(fields)
	return string(raw), err
}

// receiptMarker 与可消费的票据摘要互不通用。
func receiptMarker(digest string) string { return ticketDigest("per-activation-receipt:" + digest) }
