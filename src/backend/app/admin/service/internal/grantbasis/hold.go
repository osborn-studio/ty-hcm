// 已清点企业缺核准件的新授权只登记申请。授权原件、角色投影和来源依据都不写，任何核权读取都看不到它。
package grantbasis

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
)

// 申请和处理各用固定的受理类别，避开人事受理保留的前缀。
const (
	HoldAction  = "GRANT_HOLD"         // 登记待核申请
	HoldApprove = "GRANT_HOLD_APPROVE" // 第二位管理员核准
	HoldDrop    = "GRANT_HOLD_DROP"    // 放弃申请
)

// ErrHeld 申请已经存下但授权没有生效，调用方不得当作授予成功。
var ErrHeld = errors.New("新授权已存为待核，尚未生效，须由另一位系统管理员核准。只有一位系统管理员时会一直待核")

// HoldDetail 保存重新核算所需的完整申请，只由受理事件持有。
type HoldDetail struct {
	Kind    string               `json:"kind"`             // 核准后写入的授权类别
	User    uint32               `json:"user"`             // 受让账号
	Binding int64                `json:"binding"`          // 申请时的人员绑定
	Facts   string               `json:"facts"`            // 范围、期限、身份和原分配的摘要
	Scope   *api.AllocationInput `json:"scope,omitempty"`  // 角色范围申请
	Direct  *api.DirectChange    `json:"direct,omitempty"` // 个人授权申请
}

// Hold 是一次待核申请的受理身份和内容。
type Hold struct {
	Tenant, Book        int64      // 企业和账套
	Guard               int64      // 受理前的企业版本
	Actor, Manager      string     // 发起人的身份代次和目录人员键
	Object, Key, Digest string     // 目标对象、请求号和请求摘要
	Detail              HoldDetail // 重新核算的依据
}

// Digest 对受控值取摘要，可供核对而不能还原内容。
func Digest(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// HoldActor 两类申请使用同一种发起人格式，核准时据此复验原身份。
func HoldActor(user, member uint32, epoch int64) string {
	return fmt.Sprintf("%d/%d/%d", user, member, epoch)
}

// Held 判断新授权是否只能先存申请。未清点的企业和已有核准件的请求仍走原办理。
func Held(ctx context.Context, db *ent.Client, g Grant) (bool, error) {
	strict, err := Required(ctx, db, g.Tenant)
	if err != nil || !strict {
		return false, err
	}
	list, err := approvals()
	if err != nil {
		return false, err
	}
	// 与正式登记使用同一匹配规则，两处不会得出不同结论。
	return matched(list, g).Proof == "", nil
}

// Prior 同一发起人重试同一请求时只回到原申请。同号内容不同，或申请已经核准或放弃时拒绝。
func (h Hold) Prior(ctx context.Context, db *ent.Client) (bool, error) {
	row, err := db.HcmCommand.Query().Where(hcmcommand.TenantID(h.Tenant), hcmcommand.BookID(h.Book), hcmcommand.ActorKey(h.Actor),
		hcmcommand.ActionCode(HoldAction), hcmcommand.ObjectKey(h.Object), hcmcommand.RequestKey(h.Key)).Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if row.RequestDigest != h.Digest || row.Outcome != "ACCEPTED" {
		return false, ErrSource
	}
	return true, nil
}

// Save 受理结果为已接收，核准或放弃后才改为办结。企业版本由调用方推进。
func (h Hold) Save(ctx context.Context, tx *ent.Tx) error {
	raw, err := json.Marshal(h.Detail)
	if err != nil {
		return err
	}
	cmd, err := tx.HcmCommand.Create().SetTenantID(h.Tenant).SetBookID(h.Book).SetActorKey(h.Actor).SetActionCode(HoldAction).
		SetObjectKey(h.Object).SetRequestKey(h.Key).SetRequestDigest(h.Digest).SetTraceID(rand.Text()).
		SetOutcome("ACCEPTED").SetResultRef(Digest(h.Manager)).Save(ctx)
	if err != nil {
		return err
	}
	// 申请内容只放在同一受理的事件里，授权表没有任何新行。
	return tx.HcmEvent.Create().SetTenantID(h.Tenant).SetBookID(h.Book).SetCommandID(cmd.ID).SetTraceID(cmd.TraceID).
		SetActorKey(cmd.ActorKey).SetObjectKey(cmd.ObjectKey).SetEventCode(cmd.ActionCode).SetOutcome(cmd.Outcome).
		SetDetails(raw).SetPreviousVersion(h.Guard).SetNewVersion(h.Guard + 1).Exec(ctx)
}
