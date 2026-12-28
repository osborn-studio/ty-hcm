// 由受控部署在库外副本上配套逐件盘点，普通的水位回执不能代替去向核实。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"strings"
)

// PurgeInventory 一次批量核实所有去向，包括不存在的去向。
type PurgeInventory interface {
	Inspect(context.Context, *ent.Tx, per.PurgeSubject) ([]per.PurgeFinding, error)
}

// inventory 在锁内以实际版本读取受控证据，未接入一律待处理。
func (p *purgeTxn) inventory(ctx context.Context) error {
	source := p.repo.Inventory
	if source == nil {
		source, _ = p.repo.Journal.(PurgeInventory)
	}
	if source == nil {
		return ErrPurgePending
	}
	subject := per.PurgeSubject{Key: p.key, Version: p.row.Version}
	items, err := source.Inspect(ctx, p.Tx, subject)
	if err != nil {
		return ErrPurgePending
	}
	return p.acceptInventory(subject, items)
}

// acceptInventory 每个位置恰有一份属于本版的完整结论。
func (p *purgeTxn) acceptInventory(subject per.PurgeSubject, items []per.PurgeFinding) error {
	p.scope.Locations = 0
	for _, v := range items {
		if v.Subject != subject || !p.validFinding(v) || p.scope.Locations&v.Location != 0 {
			return ErrPurgePending
		}
		p.scope.Locations |= v.Location
	}
	if p.scope.Locations != per.AllPurgeLocations {
		return ErrPurgePending
	}
	return nil
}

// validFinding 只允许原件本身留给当前有条件的物理清除。
func (p *purgeTxn) validFinding(v per.PurgeFinding) bool {
	bit := v.Location
	if bit == 0 || bit&(bit-1) != 0 || strings.TrimSpace(v.Proof) == "" {
		return false
	}
	if bit == per.OriginalSecret {
		return p.originalFinding(v.Result)
	}
	return v.Result == "ABSENT" || v.Result == "CLEARED" || v.Result == "INDEPENDENT"
}

// originalFinding 库内原件须与锁定载体一致，外置在途件仍可凭保留的定位查证。
func (p *purgeTxn) originalFinding(result string) bool {
	if p.row.EraseState == "PURGED" {
		return result == "CLEARED"
	}
	if result == "ORIGINAL" {
		return true
	}
	// 盘点不能替代对象锁下的查证，也不能授权再次外删。
	p.objectCleared = result == "CLEARED" && p.row.EraseState == "DELETING" && p.row.ObjectKey != nil
	return p.objectCleared
}
