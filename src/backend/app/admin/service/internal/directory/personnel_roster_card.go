// 新版详情使用当次获权的完整副本。旧名册兼容逻辑仍只处理预掩码卡尾。
package directory

import (
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/per"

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

// DetailCopy 来源和可用性必须由服务端核对，不从页面提交字段生成。
type DetailCopy struct {
	DetailScope                 // 该份用途所属工作
	File           per.Original `json:"-"` // 原单照片的稳定定位，永不作为显示值返回
	Source         DetailSource // 原单与原修订
	From, Until    string       // 包含首日，不含失效日
	Current        bool         // 现值或历史独立副本
	Open           bool         // 当次用途未封闭、过期或转入限事项暂留
	Audited        bool         // 当次查看已留痕
	Key            string       // 0012 逐叶投影名
	Value          string       // 完整原值或受控材料引用
	Unit, Currency string       // 仅获权待遇使用
}

// DetailValue 金额沿用受控原文，照片仅交付另行核权的引用。
type DetailValue struct {
	Value          string // 获权值
	Unit, Currency string // 工资单位与币种
}

// private 仅使用独立敏感项，拒绝同一叶子有多份可用原值的歧义。
func (b DetailBasis) private() (map[string]DetailValue, error) {
	values := map[string]DetailValue{}
	var photo DetailCopy
	for _, c := range b.Copies {
		// 先确认副本属于当前目标，再读取获权的展示内容。
		v, ok := c.displayFor(b)
		if !ok {
			continue
		}
		// 只有同一来源的正反两件可以共用证件照片展示项。
		if _, dup := values[c.Key]; dup {
			if !photo.opposite(c) {
				return nil, roles.ErrConflict
			}
			v.Value = photo.Value + "\n" + c.Value
			photo = DetailCopy{}
		} else if c.Key == "identity.photo" {
			photo = c
		}
		values[c.Key] = v
	}
	return values, nil
}

// matches 原单严格锁定修订，当前工作之外只允许取当时副本。
func (c DetailCopy) matches(b DetailBasis) bool {
	t := b.Target
	if !c.Open || !c.Audited || c.DetailScope != t.DetailScope {
		return false
	}
	if t.Source != (DetailSource{}) {
		return !c.Current && c.Source == t.Source
	}
	if !c.Current && !c.Source.valid() {
		return false
	}
	return c.Current == (b.Current && t.Day == b.Today) && c.covers(t.Day)
}

// covers 日期不明或超出当时可见期间的副本不返回。
func (c DetailCopy) covers(day string) bool {
	if _, err := per.BusinessPeriod(c.From, ""); err != nil || c.From > day {
		return false
	}
	if c.Until == "" {
		return true
	}
	_, err := per.BusinessPeriod(c.Until, "")
	return err == nil && day < c.Until
}

// displayFor 同一目标的展示与下载索引共用归属和内容检查。
func (c DetailCopy) displayFor(b DetailBasis) (DetailValue, bool) {
	if !c.matches(b) || c.File != (per.Original{}) && !c.fileCategory() {
		return DetailValue{}, false
	}
	if strings.TrimSpace(c.Value) == "" || strings.ContainsAny(c.Value, "*＊") {
		return DetailValue{}, false
	}
	switch c.Key {
	case "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.number", "bank.holder", "bank.photo":
		return DetailValue{Value: c.Value}, true
	case "salary", "history.salary":
		return DetailValue{Value: c.Value, Unit: c.Unit, Currency: c.Currency}, c.Unit != "" && c.Currency != ""
	}
	return DetailValue{}, false
}
