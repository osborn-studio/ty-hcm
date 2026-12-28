// 本人办理的查阅和变更独立留证，不记录明文、文件内容或业务值摘要。
package data

import (
	"context"
	"crypto/rand"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/roles"
)

// LogDetail 只为实际投影的资料建查阅记录。同一份整卡和证件分别只登记一次。
func (e SelfEntry) LogDetail(ctx context.Context, tx *ent.Tx, values map[string]string, reasons map[int64]string) error {
	ids := map[int64]string{e.Form.Content.Offer: "OFFER"}
	for key := range values {
		item := selfItem(key)
		if item == "" {
			continue
		}
		val := e.Form.Content.Fields[key]
		if val.Source == "SHARED" && key == "identity.kind" {
			item = "ID"
		}
		ids[val.Ref] = item
	}
	// 本人能看到的退回说明也按独立密文登记。
	for id := range reasons {
		ids[id] = "REASON"
	}
	return e.logGrants(ctx, tx, ids)
}

// logGrants 用当前本人入口、原单版本和资料引用绑定授准，不提供审批凭据。
func (e SelfEntry) logGrants(ctx context.Context, tx *ent.Tx, ids map[int64]string) error {
	d, s := e.Row, e.Scope()
	rows := make([]*ent.HcmPerViewLogCreate, 0, len(ids))
	for id, item := range ids {
		if id <= 0 {
			return roles.ErrConflict
		}
		digest := sumText([]byte(fmt.Sprintf("self/%d/%d/%d/%d/%d", s.Access, s.Version, d.RevisionID, d.Version, id)))
		row := tx.HcmPerViewLog.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(d.CaseID).SetRevisionID(d.RevisionID).
			SetUserID(int64(s.User)).SetBindingID(s.Binding).SetPurpose("ENTRY_SELF").SetFieldCode(item).SetSecretID(id).
			SetTraceKey(perlog.Trace(ctx)).SetScopeDigest(digest).SetReadKey(rand.Text()).SetPhase("GRANTED")
		rows = append(rows, row)
	}
	return tx.HcmPerViewLog.CreateBulk(rows...).Exec(ctx)
}

// AuditChange 保存、签署和回应只为首次实际变更写一次事件与变更引用。
func (e SelfEntry) AuditChange(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand) (*ent.HcmPerDocket, error) {
	after, err := tx.HcmPerDocket.Get(ctx, e.Row.ID)
	if err != nil {
		return nil, err
	}
	if after.RevisionID != e.Row.RevisionID || after.Version != e.Row.Version+1 || cmd.ActorKey != e.CommandActor() {
		return nil, roles.ErrConflict
	}
	return after, entryAudit(ctx, tx, cmd, after)
}
