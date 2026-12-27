// 原申请换版只移动办理中的引用，旧版受控快照留在原修订。
package directory

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// advanceEntryForm 更新前核实旧版登记，再在原办理单的同一次条件写入中切换表单。
func (t *approvalTicket) advanceEntryForm(row *ent.HcmPerDocket, update *ent.HcmPerDocketUpdateOne) error {
	if row.Kind == "ENTRY" && row.RevisionID != t.row.ID {
		raw, err := data.RevisedEntryForm(t.ctx, t.Tx, row, t.row)
		if err != nil {
			return err
		}
		update.SetForm(raw)
	}
	return update.Exec(t.ctx)
}

// keepEntryForm 归档原修订的受控定位与实际换版命令，不使用经办人替换退回人的身份。
func (t *approvalTicket) keepEntryForm(c *ent.HcmCommand) error {
	d := t.owners.docket
	if d.Kind != "ENTRY" || d.RevisionID == t.row.ID {
		return nil
	}
	var saved struct{ Revision int64 }
	if json.Unmarshal(d.Form, &saved) != nil {
		return ErrConflict
	}
	if saved.Revision == 0 {
		return nil
	}
	// 未归属材料的旧稿无须追加本记录。原件仍须通过正式查阅流程逐份验权。
	return t.Tx.HcmPerEvidence.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).
		SetCommandID(c.ID).SetActorKey(t.me.Person).SetMemberID(int64(t.me.MembershipID)).SetBindingID(t.me.BindingID).
		SetEventKey("ENTRY_REVISE").SetEdition(d.Version).SetBasis(d.Form).SetDigest(orgDigest(d.Form)).Exec(t.ctx)
}
