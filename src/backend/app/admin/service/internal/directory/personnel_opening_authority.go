// 启用原件与双方权限的冻结依据，核对时从原成员重查并覆盖全部相关账套。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// openingActor 是本次核权的实际账号、成员、代次和自然人根。
type openingActor struct {
	User   uint32 // 平台账号
	Member uint32 // 企业成员
	Epoch  int64  // 账号代次
	Key    string // 自然人根
}

// openingGrant 记录一本账套内覆盖该范围的实际授权来源。
type openingGrant struct {
	Book       int64  // 办理账套
	Catalog    string // 核准目录版本
	ItemID     string // 核准事项
	DirectID   int64  // 个人直授
	Assignment int64  // 角色分配
	Grant      int64  // 角色授权
	Role       int64  // 角色标识
}

// openingBookProof 保存一本账套已核的目录、授权行与业务日期。
type openingBookProof struct {
	cat   scopecatalog.Catalog
	proof scopeproof.Inspection
	q     policy.Request
	items map[string]scopecatalog.Item
}

// freezeOpening 同一原件与依据才允许采用。核对人另按本次权限检查。
func (x *openingSession) freezeOpening(t perstore.ImportTemplateRef) error {
	extra, err := x.openingExistingAreas()
	if err != nil {
		return err
	}
	maker, err := x.openingMaker(extra)
	if err != nil {
		return err
	}
	f := &x.frozen
	f.Maker = maker.Basis
	numbers := map[string]string{}
	var deps []int64
	for _, y := range x.parts {
		// 冻结依据包含每家公司原号与已核准规则版本。
		numbers[y.post.EmployerKey] = y.row.Values["原工号"]
		deps = append(deps, y.rule.Enable.ID, y.rule.Rule.PolicyID, y.post.ID, y.duty.Duty.ID, y.duty.Payroll.ID)
	}
	f.Facts = orgDigest(x.unit, t, deps, f.Maker, f.Binding, f.Attempt)
	// 每家公司原号必须先查历史水位。
	return x.checkNumbers(numbers)
}

// checkNumbers 未核准跳号前不办理。
func (x *openingSession) checkNumbers(numbers map[string]string) error {
	f := x.frozen
	q := data.OpeningNumbers{Tenant: x.lookup.Tenant, Person: f.Subject, Original: numbers}
	raised, err := data.CheckOpeningNumbers(x.ctx, x.Tx, q)
	if err != nil {
		return err
	}
	if len(raised) != 0 {
		return roles.ErrConflict
	}
	return nil
}

// openingMaker 再核原账号代次、实际成员和全部相关账套的同一授权。
func (x *openingSession) openingMaker(extra []per.ActionArea) (per.ActionAuthority, error) {
	f := x.frozen
	actor := openingActor{User: f.User, Member: f.Member, Epoch: f.Epoch, Key: f.Actor}
	if actor.User == 0 || actor.Member == 0 || actor.Key == "" {
		return per.ActionAuthority{}, roles.ErrForbidden
	}
	return x.openingAuthority("enroll_submit", actor, extra)
}

// checkerActor 取当前核对会话的实际人员信息。
func (x *openingSession) checkerActor() openingActor {
	a := x.subject
	return openingActor{User: a.UserID, Member: a.MembershipID, Epoch: a.Epoch, Key: x.access.q.Actor}
}

// openingExistingAreas 读取在册人员的全部现职范围，提交前也纳入双人授权。
func (x *openingSession) openingExistingAreas() ([]per.ActionArea, error) {
	if x.frozen.Person == 0 {
		return nil, nil
	}
	q := data.OpeningFactQuery{Tenant: x.lookup.Tenant, Person: x.frozen.Person, Root: x.frozen.Subject, Keys: x.vault.Keys, At: x.Now}
	works, err := data.LoadOpeningActive(x.ctx, x.Tx, q)
	if err != nil {
		return nil, err
	}
	return openingWorkAreas(works), nil
}

// openingAuthority 逐本账套重核完整授权，不能把当前账套权限外推到其他公司。
func (x *openingSession) openingAuthority(action string, actor openingActor, extra []per.ActionArea) (per.ActionAuthority, error) {
	areas, err := x.openingAreas(extra)
	if err != nil {
		return per.ActionAuthority{}, err
	}
	grants, err := x.openingGrants(areas, action, actor)
	if err != nil {
		return per.ActionAuthority{}, err
	}
	basis := orgDigest([]any{x.lookup.Tenant, action, actor, areas, grants})
	return per.ActionAuthority{Tenant: x.lookup.Tenant, Root: actor.Key, Action: action, Areas: areas, Basis: basis, Salary: true}, nil
}

// openingAreas 保留文件行在前，再补已在册公司在其他账套的完整范围。
func (x *openingSession) openingAreas(extra []per.ActionArea) ([]per.ActionArea, error) {
	areas := make([]per.ActionArea, 0, len(x.parts)+len(extra))
	for _, y := range x.parts {
		if y.post == nil || y.post.EmployerKey == "" || y.post.OrgID <= 0 {
			return nil, roles.ErrForbidden
		}
		areas = append(areas, per.ActionArea{Book: x.lookup.Book, Company: y.post.EmployerKey, Store: fmt.Sprint(y.post.OrgID)})
	}
	for _, v := range extra {
		// 既有公司在其他账套的范围必须真实可定位。
		if v.Book < 1 || v.Company == "" || v.Store == "" {
			return nil, roles.ErrForbidden
		}
		// 与文件行重合的范围只保留一次。
		if !containsArea(areas, v) {
			areas = append(areas, v)
		}
	}
	return areas, nil
}

// openingGrants 每本账套只取当前仍有效且覆盖对应门店的授权行。
func (x *openingSession) openingGrants(areas []per.ActionArea, action string, actor openingActor) ([]openingGrant, error) {
	books, err := x.openingBooks(areas, actor)
	if err != nil {
		return nil, err
	}
	grants := make([]openingGrant, 0, len(areas))
	for _, area := range areas {
		// 每一家相关公司都要有覆盖该门店的当前授权。
		grant, ok := x.openingMatch(books[area.Book], area, action)
		if !ok {
			return nil, roles.ErrForbidden
		}
		grants = appendUniqueGrant(grants, grant)
	}
	return grants, nil
}

// openingBooks 各账套按当地业务日重算目录和授权，同账套只取一次。
func (x *openingSession) openingBooks(areas []per.ActionArea, actor openingActor) (map[int64]*openingBookProof, error) {
	days, err := x.openingBookDays(areas)
	if err != nil {
		return nil, err
	}
	// 账套内多家公司共用同次核权结果，门店范围仍需逐个验证。
	books := map[int64]*openingBookProof{}
	for _, area := range areas {
		if books[area.Book] != nil {
			continue
		}
		proof, err := x.openingBook(area.Book, actor, days[area.Book])
		if err != nil {
			return nil, err
		}
		books[area.Book] = proof
	}
	return books, nil
}

// openingBookDays 同一事务时刻按目标账套时区确定权限起止日。
func (x *openingSession) openingBookDays(areas []per.ActionArea) (map[int64]string, error) {
	var ids []int64
	for _, a := range areas {
		ids = append(ids, a.Book)
	}
	rows, err := x.Tx.HcmBook.Query().Where(hcmbook.TenantID(x.lookup.Tenant), hcmbook.IDIn(ids...)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	// 不使用提交方日期为缺失或非法时区兜底。
	days := map[int64]string{}
	for _, book := range rows {
		days[book.ID], err = orgclock.Day(x.Now, book.TimeZone)
		if err != nil {
			return nil, err
		}
	}
	return days, nil
}

// openingBook 用保存的账号代次在目标账套独立重算目录与授权，不信任客户端范围。
func (x *openingSession) openingBook(book int64, actor openingActor, day string) (*openingBookProof, error) {
	q := x.access.q
	q.Book, q.Actor, q.Member, q.Date = book, actor.Key, int64(actor.Member), day
	cat, err := scopecatalog.Load(uint32(q.Tenant), book)
	if err != nil {
		return nil, roles.ErrForbidden
	}
	// 以保存的账号代次独立核验目标账套，不借用当前会话范围。
	key := scopeproof.Key{TenantID: uint32(q.Tenant), UserID: actor.User, MembershipID: actor.Member, Epoch: actor.Epoch, BookID: book, At: x.Now}
	proof, err := scopeproof.Inspect(x.ctx, x.Tx.Client(), key, cat)
	if err != nil {
		return nil, err
	}
	items := personnelItems(cat)
	if items == nil {
		return nil, roles.ErrForbidden
	}
	return &openingBookProof{cat: cat, proof: proof, q: q, items: items}, nil
}

// openingMatch 只接受同一动作、同一受控对象且未被显式拒绝的授权行。
func (x *openingSession) openingMatch(b *openingBookProof, area per.ActionArea, action string) (openingGrant, bool) {
	for _, row := range b.proof.Rows {
		it, ok := b.items[row.ItemID]
		if !ok || it.Action != action || row.Kind != "STORE" || row.BookID != area.Book || row.Key != area.Store {
			continue
		}
		if b.proof.Denied(b.cat, it.ID, row.ObjectID) || !personnelAllowed(b.q, it, row) {
			continue
		}
		return openingGrant{Book: area.Book, Catalog: b.cat.Version, ItemID: it.ID, DirectID: row.DirectID,
			Assignment: row.AssignmentID, Grant: row.GrantID, Role: row.RoleID}, true
	}
	return openingGrant{}, false
}

// openingWorkAreas 以稳定顺序汇总已在册公司的范围和门店。
func openingWorkAreas(works []perstore.OpeningWork) []per.ActionArea {
	out := make([]per.ActionArea, 0, len(works))
	for _, w := range works {
		if !containsArea(out, w.Area) {
			out = append(out, w.Area)
		}
	}
	return out
}

// containsArea 同一范围只保留一次，避免授权基准重复。
func containsArea(areas []per.ActionArea, v per.ActionArea) bool {
	for _, a := range areas {
		if a == v {
			return true
		}
	}
	return false
}

// appendUniqueGrant 同一授权行覆盖多个范围时只记一次。
func appendUniqueGrant(grants []openingGrant, g openingGrant) []openingGrant {
	for _, old := range grants {
		if old == g {
			return grants
		}
	}
	return append(grants, g)
}
