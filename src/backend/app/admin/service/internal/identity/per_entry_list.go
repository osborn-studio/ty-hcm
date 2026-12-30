// 仅将本人有权读取的单据定位交给本人服务。原单详情、附件仍需逐次核准。
package identity

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
)

// EntryListItem 取消单只交付状态提示，禁止用于读取详情。
type EntryListItem struct {
	Scope      EntryScope // 服务内原单定位
	StatusOnly bool       // 仅可读取状态
}

// EntryList 本人单据列表不依赖选账，也不接受外部人员或账套参数。
func (m *Manager) EntryList(ctx context.Context, token string) ([]EntryListItem, error) {
	return withEntrySession(ctx, m, token, listEntries)
}

// myEntries 所有列表、详情和文件都使用同一绑定、代次和到期条件。
func (m *Manager) myEntries(k EntryScope) *ent.HcmPerEntryAccessQuery {
	return m.db.HcmPerEntryAccess.Query().Where(e.TenantID(int64(k.Tenant)), e.UserID(int64(k.User)), e.MemberID(int64(k.Member)),
		e.Epoch(k.Epoch), e.BindingID(k.Binding), e.StateNEQ("INVALID"), e.Or(e.ExpiresAtIsNil(), e.ExpiresAtGT(m.now())))
}

// listEntries 批量确认原单属于当前企业的 PER 单据，逐单再核账套。
func listEntries(ctx context.Context, m *Manager, k EntryScope) ([]EntryListItem, error) {
	rows, err := m.myEntries(k).Order(ent.Asc(e.FieldID)).All(ctx)
	if err != nil {
		return nil, queryError(err)
	}
	ids := visibleCaseIDs(rows)
	// 待核关联不带出原单，不查询空集合。
	if len(ids) == 0 {
		return nil, nil
	}
	cases, err := m.db.HcmCase.Query().Where(c.TenantID(int64(k.Tenant)), c.IDIn(ids...), c.BusinessCode("PER")).Select(c.FieldID, c.FieldBookID).All(ctx)
	if err != nil {
		return nil, queryError(err)
	}
	hidden, err := (EntryCut{Tenant: int64(k.Tenant), At: m.now()}).Ended(ctx, m.db, ids)
	if err != nil {
		return nil, queryError(err)
	}
	return k.confirmList(rows, activeEntries(cases, hidden)), nil
}

// activeEntries 不沿用已经截止的入职定位。
func activeEntries(cases []*ent.HcmCase, hidden map[int64]bool) []*ent.HcmCase {
	visible := cases[:0]
	for _, c := range cases {
		if !hidden[c.ID] {
			visible = append(visible, c)
		}
	}
	return visible
}

// visibleCaseIDs 排除未核准和状态未知的原单。
func visibleCaseIDs(rows []*ent.HcmPerEntryAccess) []int64 {
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		if entryAction(r, "STATUS") {
			ids = append(ids, r.CaseID)
		}
	}
	return ids
}

// confirmList 只提供内部定位和允许的最小用途，不带出正文。
func (k EntryScope) confirmList(rows []*ent.HcmPerEntryAccess, cases []*ent.HcmCase) []EntryListItem {
	books := map[int64]int64{}
	for _, r := range cases {
		books[r.ID] = r.BookID
	}
	out := make([]EntryListItem, 0, len(cases))
	// 其他账套或来源不完整的单据一律隐藏。
	for _, r := range rows {
		if books[r.CaseID] != r.BookID || !entryAction(r, "STATUS") {
			continue
		}
		k.Case, k.Book, k.Access, k.Version, k.State = r.CaseID, r.BookID, r.ID, r.Version, r.State
		out = append(out, EntryListItem{Scope: k, StatusOnly: r.State == "CANCELLED"})
	}
	return out
}
