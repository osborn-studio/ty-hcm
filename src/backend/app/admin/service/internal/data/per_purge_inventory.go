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
	if p.repo.Journal == nil && p.scope.Locations == per.AllPurgeLocations {
		return nil
	}
	source, ok := p.repo.Journal.(PurgeInventory)
	if !ok {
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
		if v.Subject != subject || !validFinding(v) || p.scope.Locations&v.Location != 0 {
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
func validFinding(v per.PurgeFinding) bool {
	bit := v.Location
	if bit == 0 || bit&(bit-1) != 0 || strings.TrimSpace(v.Proof) == "" {
		return false
	}
	if bit == per.OriginalSecret {
		return v.Result == "ORIGINAL" || v.Result == "CLEARED"
	}
	return v.Result == "ABSENT" || v.Result == "CLEARED" || v.Result == "INDEPENDENT"
}
