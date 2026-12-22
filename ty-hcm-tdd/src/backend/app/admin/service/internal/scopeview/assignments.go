// 读取本账套的未结束分配，保留每一条实际授权的身份。
package scopeview

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopelimit"
)

// assignments 当前和预约分配均计入影响人数，已撤销、已到期者不计。
func (b *batch) assignments() error {
	rows, err := b.db.HcmAssignment.Query().Where(hcmassignment.TenantID(b.TenantID), hcmassignment.BookID(b.BookID),
		hcmassignment.RoleIDIn(b.ids...), hcmassignment.ValidUntilGT(b.At),
		hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(b.At))).
		Order(ent.Asc(hcmassignment.FieldID)).All(b.ctx)
	if err != nil {
		return err
	}
	return b.countMembers(rows)
}

// countMembers 同一成员可有多个不重叠的分配期间，按角色单独去重。
func (b *batch) countMembers(rows []*ent.HcmAssignment) error {
	seen := make(map[[2]int64]bool)
	for _, a := range rows {
		end := until(a.ValidUntil, a.RevokedAt)
		if !end.After(a.ValidFrom) {
			continue
		}
		r := b.entries[a.RoleID]
		key := [2]int64{a.RoleID, a.MembershipID}
		if !seen[key] {
			r.view.Members++
			seen[key] = true
		}
		// 仅将当前选定成员的个人范围带入编辑。
		if err := r.track(a, end); err != nil {
			return err
		}
	}
	return nil
}

// track 单个编辑器无法无损表达不同时间段的授权，禁止取并集或静默忽略。
func (r *reader) track(a *ent.HcmAssignment, end time.Time) error {
	if r.MemberID != 0 && a.MembershipID != r.MemberID {
		return nil
	}
	r.view.AssignmentIDs = append(r.view.AssignmentIDs, a.ID)
	// 角色上限查询只返回分配编号，不读个人选择。
	if r.MemberID == 0 {
		return nil
	}
	// 不允许把上一身份的未结束分配带入本次编辑。
	if r.BindingID != 0 && (a.BindingID == nil || *a.BindingID != r.BindingID) {
		return roles.ErrConflict
	}
	if r.view.Assigned {
		return roles.ErrConflict
	}
	r.view.Assigned = true
	r.assignedAt = a.CreatedAt
	r.view.From, r.view.Until = a.ValidFrom, end
	return nil
}

// members 仅加载当前成员的分配范围，不按对象逐一查库。
func (b *batch) members() error {
	if err := b.assignments(); err != nil || b.MemberID == 0 {
		return err
	}
	var assignments []int64
	// 同一成员同一角色最多保留一个可编辑段。
	for _, r := range b.entries {
		assignments = append(assignments, r.view.AssignmentIDs...)
	}
	if len(assignments) == 0 {
		return nil
	}
	rows, err := b.db.HcmMemberScope.Query().Where(hcmmemberscope.TenantID(b.TenantID), hcmmemberscope.BookID(b.BookID),
		hcmmemberscope.RoleIDIn(b.ids...), hcmmemberscope.AssignmentIDIn(assignments...),
		hcmmemberscope.IncludeChildren(false), hcmmemberscope.ValidUntilGT(b.At),
		hcmmemberscope.Or(hcmmemberscope.RevokedAtIsNil(), hcmmemberscope.RevokedAtGT(b.At))).All(b.ctx)
	if err != nil {
		return err
	}
	return b.selectMembers(rows)
}

// selectMembers 同时校验分配编号和角色归属，防止将不同角色的条件串用。
func (b *batch) selectMembers(rows []*ent.HcmMemberScope) error {
	grouped := make(map[int64][]*ent.HcmMemberScope)
	for _, row := range rows {
		r := b.entries[row.RoleID]
		if !r.view.Assigned || r.view.AssignmentIDs[0] != row.AssignmentID {
			return roles.ErrConflict
		}
		grouped[row.RoleID] = append(grouped[row.RoleID], row)
	}
	// 按角色核对个人选择。
	for id, rows := range grouped {
		if err := b.entries[id].selectMember(rows); err != nil {
			return err
		}
	}
	return nil
}

// selectMember 只在相同授权修订内匹配对象及日期，排序遵循目录。
func (r *reader) selectMember(rows []*ent.HcmMemberScope) error {
	byGrant := make(map[int64][]*ent.HcmMemberScope)
	for _, row := range rows {
		byGrant[row.GrantID] = append(byGrant[row.GrantID], row)
	}
	// 仅对可分配的事项回读明示选择。
	for i := range r.view.Items {
		item := &r.view.Items[i]
		if !item.Usable {
			continue
		}
		if err := r.readSelection(item, byGrant[item.GrantID]); err != nil {
			return err
		}
	}
	return nil
}

// readSelection 日期仅限本事项，不受另一个事项的日期段影响。
func (r *reader) readSelection(item *Item, rows []*ent.HcmMemberScope) error {
	selected := make(map[string]bool)
	for _, row := range rows {
		id := r.limits[item.GrantID][leaf(row)]
		if id == "" || !r.overlap(item, row) {
			continue
		}
		// 同一事项的所有选中行必须共用一段业务日期。
		from, to := row.DateFrom.Format(time.DateOnly), row.DateTo.Format(time.DateOnly)
		if from > to || item.DateFrom != "" && (item.DateFrom != from || item.DateTo != to) {
			return roles.ErrConflict
		}
		item.DateFrom, item.DateTo = from, to
		selected[id] = true
	}
	// 按核准目录排序，禁止凭不同数据库返回顺序推断用户修改。
	for _, id := range item.Limit {
		if selected[id] {
			item.Selected = append(item.Selected, id)
		}
	}
	return nil
}

// overlap 当前或预约范围必须能与原分配及本次授权共同生效。
func (r *reader) overlap(item *Item, row *ent.HcmMemberScope) bool {
	start := row.ValidFrom
	if start.Before(r.view.From) {
		start = r.view.From
	}
	if start.Before(r.At) {
		start = r.At
	}
	// 只回填原归属仍有效的选择，防止编辑其他事项时自动续授已调动门店。
	end, ok := r.Organizations.Until(row, r.assignedAt, until(row.ValidUntil, row.RevokedAt))
	return ok && start.Before(r.view.Until) && start.Before(item.Until) && start.Before(end)
}

// leaf 工资组属于原始对象条件，不按名称拼接。
func leaf(row *ent.HcmMemberScope) scopelimit.Object {
	key := scopelimit.Object{Kind: row.ScopeKind, Key: row.ScopeKey, Source: row.SourceVersion}
	if row.GroupKey != nil {
		key.Group = *row.GroupKey
	}
	return key
}
