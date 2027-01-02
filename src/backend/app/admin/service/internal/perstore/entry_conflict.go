// 同公司在办入职只向当前经办提示其有权核对的原单。
package perstore

import (
	"context"
	"errors"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	x "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	"go-wind-admin/app/admin/service/internal/flow"
)

// EntryConflict 仅在同账、同店且本人仍是经办时携带原单号或名单说明。
type EntryConflict struct {
	caseID  int64 // 未获准指向原单时保持为空。
	opening bool  // 发单人本人送交的在职名单仍待核对。
}

// Error 不向无权经办披露冲突对象、门店、原单号或数量。
func (c EntryConflict) Error() string {
	if c.opening {
		return "该员工在你送交的在职名单里，还在等另一位 HR 核对。核对有结果后再发起入职。"
	}
	if c.caseID == 0 {
		return "请联系有权限的 HR 办理"
	}
	return fmt.Sprintf("该员工在本公司已有在办入职单 %d，请先核对原单。", c.caseID)
}

// Unwrap 沿用办理冲突分类，外层事务不得将其当作依赖故障重试。
func (c EntryConflict) Unwrap() error { return flow.ErrConflict }

// ReserveEntry 发单在企业锁内沿原唯一业务键核实占用，唯一索引仍作最终保护。
func ReserveEntry(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) error {
	if tx == nil || row == nil || row.Kind != "ENTRY" || row.SubjectKey == "" || row.CompanyKey == "" {
		return flow.ErrInvalid
	}
	key, err := exclusionKey(row.Kind, row.SubjectKey, row.CompanyKey)
	if err != nil {
		return err
	}
	slot, err := tx.HcmPerExclusion.Query().Where(x.TenantID(row.TenantID), x.SlotKey(key), x.ClosedAtIsNil()).Only(ctx)
	if ent.IsNotFound(err) {
		// 锁内未见原单时仍按原路径占用，写入冲突不能泄露未查明的单据。
		err = ReserveDocket(ctx, tx, row)
		if errors.Is(err, flow.ErrConflict) {
			return EntryConflict{}
		}
		return err
	}
	if err != nil {
		return err
	}
	return entryConflict(ctx, tx, row, slot)
}

// entryConflict 只认同一原单当前指派与本次已核身份，跨账、跨店或换人一律隐藏。
func entryConflict(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, slot *ent.HcmPerExclusion) error {
	visible, err := tx.HcmPerDocket.Query().Where(d.TenantID(row.TenantID), d.BookID(row.BookID), d.Kind("ENTRY"),
		d.CaseID(slot.CaseID), d.RevisionID(slot.RevisionID), d.CompanyKey(row.CompanyKey), d.OrgID(row.OrgID),
		d.SubjectKey(row.SubjectKey), d.OwnerMember(row.OwnerMember), d.OwnerBindingID(row.OwnerBindingID)).Exist(ctx)
	if err != nil {
		return err
	}
	if !visible {
		return EntryConflict{}
	}
	return EntryConflict{caseID: slot.CaseID}
}
