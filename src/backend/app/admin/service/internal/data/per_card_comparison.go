// 在本次原照返回事务内核对整卡来源和用途，交付失败时不返回任何录入值。
package data

import (
	"context"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	sc "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
)

// CardEntryRef 本代核看的整卡和照片必须来自同一修订。
type CardEntryRef struct {
	Photo    int64  // 原照
	Edition  int64  // 原照版
	Card     string // 不变密文编号
	version  int64  // 录入所在修订版
	revision int64  // 换卡修订
	command  int64  // 原提交命令
}

// CardEntry 仅读当前修订的定位，不解封任何录入。
func CardEntry(ctx context.Context, db *ent.Client, row *ent.HcmPerReview) (CardEntryRef, error) {
	rev, err := db.HcmRevision.Query().Where(rv.TenantID(row.TenantID), rv.BookID(row.BookID), rv.ID(row.RevisionID), rv.FormKey("card")).Only(ctx)
	if err != nil {
		return CardEntryRef{}, err
	}
	var ref CardEntryRef
	if json.Unmarshal(rev.Payload, &ref) != nil || ref.Photo <= 0 || ref.Edition <= 0 || ref.Card == "" {
		return CardEntryRef{}, errSecret
	}
	ref.revision, ref.version, ref.command = rev.ID, rev.Version, row.CommandID
	return ref, nil
}

// Version 绑定原提交和录入的稳定编号，不对卡号明文取摘要。
func (e CardEntryRef) Version() string {
	return sumText([]byte(fmt.Sprintf("%d/%d/%d/%s", e.revision, e.version, e.command, e.Card)))
}

// CardTransfer 仅原照交付事务持有待比对正文，不写入查阅日志。
type CardTransfer struct {
	ViewRepo              // 沿用授准、逐块检查和失败处理
	Entry    CardEntryRef // 当前修订的密封定位
	Person   int64        // 待核本人
	Bank     string       `json:"-"` // 开户行
	Number   string       `json:"-"` // 待采用卡号
}

// Returned 原照交付最后一步，同一核看键复验通过才可同时交付整卡。
func (c *CardTransfer) Returned(ctx context.Context, t per.ViewTicket) error {
	f, p, err := c.begin(ctx, t.Request)
	if err != nil {
		return err
	}
	defer cleanup.Finish(f.Rollback)
	if f.grant.Route.Purpose != "CARD" || !f.canAdvance(ctx, p, t.ReadKey, "RETURNED") {
		return errSecret
	}
	// 交付和回执共用当前整卡版本与原照授准，任一步失败均回滚。
	var entry struct{ Name, Number string }
	body, err := c.openEntry(ctx, f)
	defer clear(body)
	if err != nil || json.Unmarshal(body, &entry) != nil || entry.Name == "" || entry.Number == "" {
		return errSecret
	}
	if f.append(ctx, p, t.ReadKey, "RETURNED") != nil || f.Commit() != nil || !f.live(ctx) {
		return errSecretFault
	}
	c.Bank, c.Number = entry.Name, entry.Number
	return nil
}

// openEntry 经办命令、本人、账套、用途均须匹配，重新密封不改变业务定位。
func (c *CardTransfer) openEntry(ctx context.Context, f *viewFrame) ([]byte, error) {
	route := f.grant.Route
	row, err := f.HcmPerSecret.Query().Where(sc.TenantID(route.Tenant), sc.PersonID(c.Person), sc.Item("CARD"), sc.UID(c.Entry.Card),
		sc.CommandID(c.Entry.command), sc.EraseState("OPEN"), sc.EraseEpoch(0), sc.PurgedAtIsNil(), sc.CipherNotNil(), sc.ObjectKeyIsNil()).ForUpdate().Only(ctx)
	if err != nil {
		return nil, errSecret
	}
	q := SecretRead{Ref: reference(row), Book: route.Book, Scope: "card/change"}
	use, err := c.Store.Uses.current(ctx, f.Tx, q)
	if err != nil || !usable(use) {
		return nil, errSecret
	}
	f.expire(use.DueAt)
	f.expire(use.UseUntil)
	return c.Store.Keys.verify(row)
}
