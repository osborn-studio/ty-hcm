// 在本次原照返回事务内核对整卡来源和用途，交付失败时不返回任何录入值。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	rt "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	sc "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
)

// CardEntryRef 本代核看的整卡和照片必须来自同一修订。
type CardEntryRef struct {
	works    []int64 // 冻结范围内全部工作
	Photo    int64   // 原照
	Edition  int64   // 原照版
	Card     string  // 不变密文编号
	version  int64   // 录入所在修订版
	revision int64   // 换卡修订
	command  int64   // 原提交命令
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
	// 只按冻结工作核原卡的在用用途。
	var scope struct{ Works []int64 }
	if json.Unmarshal(rev.Payload, &scope) != nil || len(scope.Works) == 0 {
		return CardEntryRef{}, errSecret
	}
	ref.works = scope.Works
	ref.revision, ref.version, ref.command = rev.ID, rev.Version, row.CommandID
	return ref, nil
}

// Version 绑定原提交和录入的稳定编号，不对卡号明文取摘要。
func (e CardEntryRef) Version() string {
	return sumText([]byte(fmt.Sprintf("%d/%d/%d/%s", e.revision, e.version, e.command, e.Card)))
}

// CardTransfer 仅原照交付事务持有待比对正文，不写入查阅日志。
type CardTransfer struct {
	OldBank   *string      `json:"-"` // 获权原卡开户行
	OldNumber *string      `json:"-"` // 当前仍可用原卡号
	ViewRepo               // 沿用授准、逐块检查和失败处理
	Entry     CardEntryRef // 当前修订的密封定位
	Person    int64        // 待核本人
	Bank      string       `json:"-"` // 开户行
	Number    string       `json:"-"` // 待采用卡号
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
	entry, err := c.newEntry(ctx, f)
	if err != nil {
		return err
	}
	if f.append(ctx, p, t.ReadKey, "RETURNED") != nil || f.Commit() != nil || !f.live(ctx) {
		return errSecretFault
	}
	c.Bank, c.Number = entry.Name, entry.Number
	return nil
}

// comparisonCard 仅在受控传输的本次事务内解密。
type comparisonCard struct {
	Name   string // 开户行
	Number string // 卡号
}

// newEntry 先核本次原照与录入，再取原卡。
func (c *CardTransfer) newEntry(ctx context.Context, f *viewFrame) (comparisonCard, error) {
	var entry comparisonCard
	body, err := c.openEntry(ctx, f)
	defer clear(body)
	if err != nil || json.Unmarshal(body, &entry) != nil || entry.Name == "" || entry.Number == "" {
		return entry, errSecret
	}
	return entry, c.previous(ctx, f)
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

// previous 原卡随当代新照一起交付，原卡用途和本次查阅必须仍有效。
func (c *CardTransfer) previous(ctx context.Context, f *viewFrame) error {
	route := f.grant.Route
	job, err := c.previousWork(ctx, f)
	if err != nil {
		return errSecret
	}
	// 工作属于哪份档案就从哪份取，合并后主档已换版时由同一入口改取主档。
	d, use, err := c.Store.dailyProfile(ctx, f.Tx, job, "CARD")
	if err != nil || d.row == nil {
		return err
	}
	f.expire(use.DueAt)
	f.expire(use.UseUntil)
	d.request.User, d.request.Binding, d.request.Purpose = route.User, route.Binding, "DETAIL"
	d.scope = f.scope
	// 开户行和卡号由同一个在用版本解封。
	raw, err := c.Store.rosterValue(ctx, f.Tx, d, use)
	defer clear(raw)
	return c.decodeBefore(raw, err)
}

// previousWork 原卡可能只用于其中一份工作，取冻结范围内仍有用途的第一份。都没有时按第一份核对，由读取环节拒绝或按无卡处理。
func (c *CardTransfer) previousWork(ctx context.Context, f *viewFrame) (*ent.HcmPerEmployment, error) {
	tenant, id := f.grant.Route.Tenant, c.Entry.works[0]
	keys := make([]string, 0, len(c.Entry.works))
	for _, work := range c.Entry.works {
		keys = append(keys, fmt.Sprintf("profile:%d:CARD", work))
	}
	use, err := f.HcmPerRetention.Query().Where(rt.TenantID(tenant), rt.ScopeKeyIn(keys...), rt.State("OPEN"), rt.EmploymentIDNotNil(),
		rt.Or(rt.UseUntilIsNil(), rt.UseUntilGT(time.Now()))).Order(ent.Asc(rt.FieldEmploymentID)).First(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}
	// 选中的只是工作，用途是否仍有效由读取环节逐项核对。
	if err == nil {
		id = *use.EmploymentID
	}
	return f.HcmPerEmployment.Query().Where(j.TenantID(tenant), j.ID(id)).Only(ctx)
}

// decodeBefore 缺少原卡任一必需项时拒绝交付。
func (c *CardTransfer) decodeBefore(raw []byte, err error) error {
	var old comparisonCard
	if err != nil || json.Unmarshal(raw, &old) != nil || old.Name == "" || old.Number == "" {
		return errSecret
	}
	c.OldBank, c.OldNumber = &old.Name, &old.Number
	return nil
}
