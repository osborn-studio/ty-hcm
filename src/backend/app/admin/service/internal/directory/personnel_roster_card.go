// 仅当前名册详情按同一授权投影独立签认的预掩码卡尾。
package directory

import (
	"time"

	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// projectCard 无卡掩码资格时不查询，同范围异常则拒绝整个详情。
func (x *rosterSession) projectCard(target *rosterLine) error {
	lines := x.cardLines(target)
	if len(lines) == 0 {
		return nil
	}
	card, err := x.readCard(target)
	if err != nil {
		return err
	}
	return applyCard(lines, card)
}

// readCard 以目标行的当前获权业务日读取唯一签认记录。
func (x *rosterSession) readCard(target *rosterLine) (perstore.RosterCard, error) {
	day, err := time.Parse(time.DateOnly, target.day)
	if err != nil {
		return perstore.RosterCard{}, roles.ErrConflict
	}
	lookup := perstore.Lookup{Tenant: x.access.q.Tenant, Book: x.Actor.BookID, Day: day}
	return lookup.RosterCard(x.ctx, x.Tx.Client(), target.person.ID)
}

// applyCard 只向审批门店与获权行门店精确一致的记录投影。
func applyCard(lines []*rosterLine, card perstore.RosterCard) error {
	lines = cardStoreLines(lines, card.Store)
	if len(lines) == 0 {
		return nil
	}
	masked, err := card.MaskedTail()
	if err != nil {
		return err
	}
	// 列表、备注和导出不会进入此投影。
	for _, line := range lines {
		line.output.CardTail = &masked
	}
	return nil
}

// cardLines 只处理当前可见、同一正式人员、同一业务日的独立掩码授权行。
func (x *rosterSession) cardLines(target *rosterLine) []*rosterLine {
	if target.person == nil {
		return nil
	}
	var lines []*rosterLine
	for _, line := range x.rows {
		if x.cardLine(line, target) {
			lines = append(lines, line)
		}
	}
	return lines
}

// cardLine 授权动作、实际门店和工资组均须与本行原始依据一致。
func (x *rosterSession) cardLine(line, target *rosterLine) bool {
	p := line.permit
	return line.person != nil && line.person.ID == target.person.ID && line.day == target.day &&
		p.Action == "roster" && p.mode("card") == "masked" && p.matches(line.item.Store, line.group)
}

// cardStoreLines 不从其他门店或其他关系拼接同一人员的卡尾。
func cardStoreLines(lines []*rosterLine, store string) []*rosterLine {
	out := lines[:0]
	for _, line := range lines {
		if store != "" && line.item.Store == store && line.permit.Row.Key == store {
			out = append(out, line)
		}
	}
	return out
}
