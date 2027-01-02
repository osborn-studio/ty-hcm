// 授权生效时解除入职专用。与授权同一事务，条件不齐时只办授权，任何写入失败都整体回滚。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// entryConvertEvent 业务记录的固定代号。不用账号类前缀，避免被当作账号的归属账套。
const entryConvertEvent = "ENTRY_CONVERT"

// entryConversion 一次授权所涉及的账号和它当前仍有专用标记的入口。
type entryConversion struct {
	grant  grantbasis.Grant         // 刚生效的授权
	person string                   // 账号关联的本人
	user   int64                    // 受让账号
	rows   []*ent.HcmPerEntryAccess // 当前代次的专用入口
}

// entryConvertDetail 只记录依据和入口编号，不含姓名、单据内容等资料。
type entryConvertDetail struct {
	Kind    string   `json:"grantKind"` // 授权类别
	Row     string   `json:"grantRow"`  // 授权编号
	Entries []string `json:"entries"`   // 解除的入口编号
}

// OpenEntryAccount 在授权的同一事务内解除受让账号的入职专用。没有专用入口或条件不齐时不做任何写入。
func OpenEntryAccount(ctx context.Context, tx *ent.Tx, g grantbasis.Grant) error {
	// 明确拒绝是在收紧权限，不能反而开放账号。
	if g.Deny {
		return nil
	}
	c := entryConversion{grant: g}
	if err := c.load(ctx, tx); err != nil || len(c.rows) == 0 {
		return err
	}
	// 资料有冲突时返回错误，由调用方连同授权一起回滚。
	ready, err := c.ready(ctx, tx)
	if err != nil || !ready {
		return err
	}
	if err = c.release(ctx, tx); err != nil {
		return err
	}
	return c.record(ctx, tx)
}

// load 由授权固定的本人关联找到账号，并锁住它当前代次的专用入口。解除过或换过代次的账号没有可办理的入口。
func (c *entryConversion) load(ctx context.Context, tx *ent.Tx) error {
	owner, err := tx.HcmPersonBinding.Query().Where(b.ID(c.grant.Binding), b.EndedAtIsNil()).Only(ctx)
	// 没有有效关联时无从确认本人，只办授权。
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	c.user, c.person = owner.UserID, owner.PersonKey
	epoch, err := tx.HcmAccountEpoch.Get(ctx, c.user)
	if err != nil {
		return err
	}
	// 范围与登录判断相同：登录时按哪些入口认定专用，这里就核对哪些入口。
	c.rows, err = tx.HcmPerEntryAccess.Query().Where(e.TenantID(c.grant.Tenant), e.UserID(c.user), e.Epoch(epoch.Version),
		e.Dedicated(true), e.StateNEQ("INVALID")).Order(e.ByID()).ForUpdate().All(ctx)
	return err
}

// ready 每张专用入口的原单都已办结，本人没有其他在办入职，并且现在在职。
func (c *entryConversion) ready(ctx context.Context, tx *ent.Tx) (bool, error) {
	cases := make([]int64, 0, len(c.rows))
	for _, r := range c.rows {
		// 入口属于另一份关联时，不能凭这次授权解除。
		if r.BindingID == nil || *r.BindingID != c.grant.Binding {
			return false, nil
		}
		cases = append(cases, r.CaseID)
	}
	closed, err := perstore.EntriesClosed(ctx, tx, c.grant.Tenant, cases)
	if err != nil || !closed {
		return false, err
	}
	// 其他公司的入职单、归并前旧档案名下的入职单，未必有本账号的入口，按本人再查一次。
	open, err := perstore.OpeningEntries(ctx, tx, per.Matter{Tenant: c.grant.Tenant, Subject: c.person})
	if err != nil || len(open) > 0 {
		return false, err
	}
	return entryEmployment{tenant: c.grant.Tenant, key: c.person, at: c.grant.At}.employed(ctx, tx)
}

// release 去掉标记并推进入口版本，旧的专用登录随即与账号不符而失效。账号代次不变，单据和到期时间也不变。
func (c *entryConversion) release(ctx context.Context, tx *ent.Tx) error {
	var open, cancelled []int64
	for _, r := range c.rows {
		if r.State == "CANCELLED" {
			cancelled = append(cancelled, r.ID)
			continue
		}
		open = append(open, r.ID)
	}
	err := tx.HcmPerEntryAccess.Update().Where(e.IDIn(open...)).SetDedicated(false).AddVersion(1).Exec(ctx)
	if err != nil {
		return err
	}
	// 已取消的入口等着到期任务收回，任务按原版本核对，推进版本会让它办不成。
	return tx.HcmPerEntryAccess.Update().Where(e.IDIn(cancelled...)).SetDedicated(false).Exec(ctx)
}

// record 挂在这次授权的受理命令下，操作人和追踪号都取自该命令，时间由业务记录自带。
func (c *entryConversion) record(ctx context.Context, tx *ent.Tx) error {
	cmd, err := tx.HcmCommand.Get(ctx, c.grant.Command)
	if err != nil {
		return err
	}
	// 编号按文本保存，与其他业务记录一致。
	detail := entryConvertDetail{Kind: c.grant.Kind, Row: strconv.FormatInt(c.grant.Row, 10)}
	for _, r := range c.rows {
		detail.Entries = append(detail.Entries, strconv.FormatInt(r.ID, 10))
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	return tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetBookID(c.grant.Book).SetCommandID(cmd.ID).SetTraceID(cmd.TraceID).
		SetActorKey(cmd.ActorKey).SetEventCode(entryConvertEvent).SetObjectKey(fmt.Sprintf("entry-account:%d", c.user)).
		SetOutcome("COMPLETED").SetDetails(raw).Exec(ctx)
}
