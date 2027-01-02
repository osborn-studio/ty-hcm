// 管理时段读取：按企业批量取回受保护系统管理员预设从核验时刻起的实际覆盖区间，供写事务核验交接。
package adminscope

import (
	"cmp"
	"context"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/grantbasis"
)

// adminCode 是系统管理员预设的稳定编码，管理覆盖只由该编码的受保护预设承担。
const adminCode = "platform:admin"

// Timeline 返回企业从核验时刻起所有启用账套上受保护系统管理员预设的实际覆盖区间。
func Timeline(ctx context.Context, db *ent.Client, tenantID uint32, at time.Time) ([]continuity.Window, error) {
	// 无效调用直接返回空窗口，不访问数据库。
	if ctx == nil || db == nil || tenantID == 0 || at.IsZero() {
		return []continuity.Window{}, nil
	}
	return (&timeline{db: db, tenantID: tenantID, at: at}).run(ctx)
}

// timelineChain 是一条落在同一启用账套上的完整允许证据。
type timelineChain struct {
	book       *ent.HcmBook        // 账套
	assignment *ent.HcmAssignment  // 分配
	grant      *ent.HcmGrant       // 允许授权
	scope      *ent.HcmMemberScope // 成员范围
}

// timeline 是一次读取内按企业批量加载的证据，查询次数固定，不随数据行数增加。
type timeline struct {
	db          *ent.Client                       // 调用方提供的客户端，通常为事务客户端
	tenantID    uint32                            // 企业
	at          time.Time                         // 核验时刻
	duty        bool                              // 只看管理分配，不看账号能否登录
	role        uint32                            // 受保护的系统管理员预设
	tenant      *ent.Tenant                       // 本企业当前有效配置
	permission  uint32                            // 真实有效的权限目录标识
	menu        uint32                            // 真实有效的菜单目录标识
	books       map[int64]*ent.HcmBook            // 本企业的启用账套
	assignments map[int64]*ent.HcmAssignment      // 预设在启用账套上的分配
	grants      map[int64]*ent.HcmGrant           // 预设在启用账套上开启入口的允许授权
	denials     map[int64][]period                // 各账套适用的显式拒绝时段
	members     map[int64]*ent.Membership         // 分配所属的成员
	memberRoles map[int64]*ent.MembershipRole     // 成员与受保护预设的当前关系
	users       map[int64]*ent.User               // 同企业正常且未锁定的平台账号
	bindings    map[int64][]*ent.HcmPersonBinding // 各账号的人员关联历史
	credentials map[int64][]*ent.UserCredential   // 各账号的有效用户名口令凭据
	epochs      map[int64]*ent.HcmAccountEpoch    // 各账号的失效版本
	chains      []timelineChain                   // 同账套上的完整允许证据
}

// run 批量加载证据后逐条求区间，读取失败时包装为受控错误并保留底层原因。
func (t *timeline) run(ctx context.Context) ([]continuity.Window, error) {
	// 读取失败不返回部分结果。
	if err := runSteps(ctx, t.steps()); err != nil {
		return nil, &fault{cause: err}
	}
	return t.resolve(), nil
}

// steps 先读管理分配的证据，再读账号能否登录的证据。
func (t *timeline) steps() []step {
	list := []step{t.loadTenant, t.loadRole, t.loadProfile, t.loadBooks, t.loadAssignments, t.loadCatalog,
		t.loadRelations, t.loadGrants, t.loadScopes, t.loadMembers, t.loadBindings, t.loadMemberRoles}
	if t.duty {
		return list
	}
	return append(list, t.loadUsers, t.loadCredentials, t.loadEpochs)
}

// runSteps 依次执行读取步骤；某步表示证据不足或读取失败即停止。
func runSteps(ctx context.Context, steps []step) error {
	// 固定步骤各执行一次，不做逐行查询。
	for _, step := range steps {
		done, err := step(ctx)
		// 读取失败不得返回部分结果。
		if err != nil {
			return err
		}
		// 证据已不足时无需继续查库。
		if done {
			break
		}
	}
	return nil
}

// loadRole 定位本企业受保护、启用、未删除的 platform:admin 预设；缺失或不唯一时没有覆盖。
func (t *timeline) loadRole(ctx context.Context) (bool, error) {
	q := t.db.Role.Query().Where(role.TenantIDEQ(t.tenantID), role.CodeEQ(adminCode), role.IsProtectedEQ(true),
		role.TypeEQ(role.TypeTenant), role.StatusEQ(role.StatusOn), role.DeletedAtIsNil()).Limit(2)
	// 平台角色须唯一，不唯一时不得选取首条。
	id, err := single(ctx, q.All, roleID)
	if err != nil || id == 0 {
		return true, err
	}
	t.role = id
	return false, nil
}

// roleID 返回平台角色标识。
func roleID(r *ent.Role) uint32 { return r.ID }

// loadBooks 只取本企业处于启用状态的账套。
func (t *timeline) loadBooks(ctx context.Context) (bool, error) {
	q := t.db.HcmBook.Query().Where(hcmbook.TenantIDEQ(int64(t.tenantID)), hcmbook.StatusEQ(bookEnabled))
	var err error
	// 账套状态已在查询条件中限制，这里全部保留。
	if t.books, err = collect(ctx, q, bookID, enabled); err != nil || len(t.books) == 0 {
		return true, err
	}
	return false, nil
}

// loadAssignments 取预设在本企业启用账套上的分配。
func (t *timeline) loadAssignments(ctx context.Context) (bool, error) {
	q := t.db.HcmAssignment.Query().Where(grantbasis.Allowed(grantbasis.Assignment, t.at), hcmassignment.TenantIDEQ(int64(t.tenantID)),
		hcmassignment.RoleIDEQ(int64(t.role)), hcmassignment.BookIDIn(keys(t.books)...))
	var err error
	// 分配的时段在求区间时核对。
	if t.assignments, err = collect(ctx, q, assignmentID, kept[*ent.HcmAssignment]); err != nil || len(t.assignments) == 0 {
		return true, err
	}
	return false, nil
}

// kept 全部保留查询条件已经限定过的行。
func kept[T any](T) bool { return true }

// loadGrants 取管理规则在本企业启用账套上属于预设的允许与显式拒绝授权。
func (t *timeline) loadGrants(ctx context.Context) (bool, error) {
	q := t.db.HcmGrant.Query().Where(hcmgrant.TenantIDEQ(int64(t.tenantID)), hcmgrant.RoleIDEQ(int64(t.role)),
		hcmgrant.BookIDIn(keys(t.books)...), hcmgrant.RuleKeyEQ(ruleKey), hcmgrant.ResourceCodeEQ(resourceCode),
		hcmgrant.ActionCodeEQ(actionCode))
	items, err := q.All(ctx)
	// 授权读取失败不得返回部分结果。
	if err != nil {
		return true, err
	}
	t.grants = make(map[int64]*ent.HcmGrant)
	t.denials = make(map[int64][]period)
	// 允许和拒绝共享目录及形态前提，分别建立索引。
	for _, g := range items {
		t.classifyGrant(g)
	}
	return len(t.grants) == 0, nil
}

// classifyGrant 把一条授权归为允许证据或账套拒绝时段，未知效果直接忽略。
func (t *timeline) classifyGrant(g *ent.HcmGrant) {
	// 允许授权按标识供成员范围挂接。
	if t.allowedGrant(g) {
		t.grants[g.ID] = g
		return
	}
	// 显式拒绝按账套记录实际时段，不要求成员范围或菜单开启。
	if t.deniedGrant(g) {
		t.addDenial(g)
	}
}

// addDenial 把显式拒绝裁剪到核验时刻及企业到期之前。
func (t *timeline) addDenial(g *ent.HcmGrant) {
	p := period{start: t.at, end: endOf(g.ValidUntil, g.RevokedAt)}
	p.from(g.ValidFrom)
	// 企业到期同样截断拒绝计算区间。
	if t.tenant.ExpiredAt != nil {
		p.until(*t.tenant.ExpiredAt)
	}
	// 空段不影响允许覆盖。
	if p.open() {
		t.denials[g.BookID] = append(t.denials[g.BookID], p)
	}
}

// loadScopes 取挂在预设分配和允许授权上的成员范围，并拼成同账套的完整证据。
func (t *timeline) loadScopes(ctx context.Context) (bool, error) {
	q := t.db.HcmMemberScope.Query().Where(hcmmemberscope.TenantIDEQ(int64(t.tenantID)), hcmmemberscope.RoleIDEQ(int64(t.role)),
		hcmmemberscope.BookIDIn(keys(t.books)...), hcmmemberscope.AssignmentIDIn(keys(t.assignments)...),
		hcmmemberscope.GrantIDIn(keys(t.grants)...))
	items, err := q.All(ctx)
	// 成员范围读取失败不得返回部分结果。
	if err != nil {
		return true, err
	}
	// 逐条把成员范围与同账套的分配、允许授权拼成完整证据。
	for _, sc := range items {
		// 分配、授权和账套须同时落在同一账套。
		a, g, b := t.assignments[sc.AssignmentID], t.grants[sc.GrantID], t.books[sc.BookID]
		if together(a, g, b) && managed(sc) {
			t.chains = append(t.chains, timelineChain{book: b, assignment: a, grant: g, scope: sc})
		}
	}
	return len(t.chains) == 0, nil
}

// loadMembers 取分配所属的成员，用于确定覆盖所属的平台账号。
func (t *timeline) loadMembers(ctx context.Context) (bool, error) {
	ids := make([]uint32, 0, len(t.chains))
	// 逐条收集分配所属的成员。
	for _, c := range t.chains {
		ids = append(ids, uint32(c.assignment.MembershipID))
	}
	q := t.db.Membership.Query().Where(membership.IDIn(ids...), membership.TenantIDEQ(t.tenantID),
		membership.StatusEQ(membership.StatusActive), membership.DeletedAtIsNil(), membership.UserIDGT(0))
	var err error
	// 成员的其他身份条件另行核对。
	if t.members, err = collect(ctx, q, memberID, kept[*ent.Membership]); err != nil || len(t.members) == 0 {
		return true, err
	}
	return false, nil
}

// memberID 返回成员标识。
func memberID(m *ent.Membership) int64 { return int64(m.ID) }

// resolve 对每条完整证据求区间，按账号和账套把相接或重叠的区间并成连续覆盖，再按账套、起点、账号升序输出。
func (t *timeline) resolve() []continuity.Window {
	groups := make(map[slot][]period)
	// 逐条证据求区间并归入所属账号和账套。
	for _, c := range t.chains {
		t.gather(groups, c)
	}
	return t.output(groups)
}

// slot 是区间的归属：同一账号在同一账套上的区间合并为连续覆盖。
type slot struct {
	user uint32 // 平台账号
	book int64  // 账套
}

// gather 求一条证据的区间并归入所属账号和账套；时段没有交集或找不到所属账号时没有覆盖。
func (t *timeline) gather(groups map[slot][]period, c timelineChain) {
	m, ok := t.members[c.assignment.MembershipID]
	// 分配找不到所属成员，或成员没有账号时没有覆盖。
	if !ok || m.UserID == nil || !t.identified(m) {
		return
	}
	p, ok := t.spanOf(c)
	// 成员和成员角色关系的有效期也参与求交。
	p = t.identityWindow(p, m)
	// 各段时段没有交集时没有覆盖。
	if !ok || !p.open() {
		return
	}
	// 按人员关联的有效时段切分，只保留分配适用的部分。
	t.addCoverage(groups, c, m, p)
}

// addCoverage 把人员关联判定后的各段覆盖归入账号和账套。
func (t *timeline) addCoverage(groups map[slot][]period, c timelineChain, m *ent.Membership, p period) {
	s := slot{user: *m.UserID, book: c.book.ID}
	// 先切除同账套的显式拒绝，再按人员关联变化细分。
	for _, allowed := range exclude(p, t.denials[c.book.ID]) {
		parts := bindingPeriods(allowed, t.bindings[int64(*m.UserID)], c.assignment.BindingID)
		groups[s] = append(groups[s], parts...)
	}
}

// output 合并每个账号在每个账套上的区间，并按账套、起点、账号升序输出。
func (t *timeline) output(groups map[slot][]period) []continuity.Window {
	rows := make([]placed, 0, len(groups))
	// 逐组合并相接或重叠的区间。
	for s, parts := range groups {
		// 同一账号在同一账套上的多段覆盖首尾相接或重叠时并成一段。
		for _, p := range coalesced(parts) {
			rows = append(rows, placed{book: s.book, window: t.windowOf(s, p)})
		}
	}
	return sorted(rows)
}

// sorted 按账套数值、起点、账号升序排列后去掉排序用的账套标识。
func sorted(rows []placed) []continuity.Window {
	// 账套按数值升序，同一账套内先按起点、再按账号。
	slices.SortFunc(rows, func(a, b placed) int {
		if diff := cmp.Compare(a.book, b.book); diff != 0 {
			return diff
		}
		if diff := a.window.Start.Compare(b.window.Start); diff != 0 {
			return diff
		}
		return cmp.Compare(a.window.UserID, b.window.UserID)
	})
	out := make([]continuity.Window, 0, len(rows))
	// 只输出区间本身。
	for _, row := range rows {
		out = append(out, row.window)
	}
	return out
}

// placed 是一条已定位到账套的覆盖区间，账套标识用于按数值排序。
type placed struct {
	book   int64             // 账套标识
	window continuity.Window // 覆盖区间
}

// windowOf 把一段覆盖落成区间：范围是账套标识的十进制字符串，账号是平台账号，终点不含。
func (t *timeline) windowOf(s slot, p period) continuity.Window {
	return continuity.Window{TenantID: t.tenantID, Scope: bookKey(s.book), UserID: s.user, Start: p.start, End: p.end}
}

// coalesced 把同一账号在同一账套上的区间按起点排序，首尾相接或重叠的并成一段。
func coalesced(parts []period) []period {
	// 起点升序，便于一次扫描完成合并。
	slices.SortFunc(parts, func(a, b period) int { return a.start.Compare(b.start) })
	merged := make([]period, 0, len(parts))
	// 逐段判断是延续上一段还是另起一段。
	for _, p := range parts {
		// 第一段，或与上一段之间留有空隙时另起一段。
		if last := len(merged) - 1; last < 0 || p.start.After(merged[last].end) {
			merged = append(merged, p)
			continue
		}
		// 首尾相接或重叠时只保留更晚的终点。
		if p.end.After(merged[len(merged)-1].end) {
			merged[len(merged)-1].end = p.end
		}
	}
	return merged
}

// period 是裁剪到核验时刻之后的一段实际覆盖，含起点、不含终点。
type period struct {
	start time.Time // 含起点
	end   time.Time // 不含终点
}

// from 把起点推迟到不早于 moment。
func (p *period) from(moment time.Time) {
	// 只保留更晚的起点。
	if moment.After(p.start) {
		p.start = moment
	}
}

// until 把终点提前到不晚于 moment。
func (p *period) until(moment time.Time) {
	// 只保留更早的终点。
	if moment.Before(p.end) {
		p.end = moment
	}
}

// open 判断区间非空：终点晚于起点。
func (p period) open() bool { return p.end.After(p.start) }

// spanOf 求分配、授权、成员范围、业务日及企业期限从核验时刻起的交集。
func (t *timeline) spanOf(c timelineChain) (period, bool) {
	loc, ok := zone(c.book)
	// 时区无法识别时不能计算自然日覆盖。
	if !ok {
		return period{}, false
	}
	p := period{start: t.at, end: nextDay(c.scope.DateTo, loc)}
	// 分配、授权、成员范围和首个业务日共同决定最晚起点。
	for _, moment := range []time.Time{dayStart(c.scope.DateFrom, loc), c.assignment.ValidFrom, c.grant.ValidFrom, c.scope.ValidFrom} {
		p.from(moment)
	}
	// 撤销只缩短原截止，所有结束时刻取最早。
	for _, moment := range []time.Time{endOf(c.assignment.ValidUntil, c.assignment.RevokedAt),
		endOf(c.grant.ValidUntil, c.grant.RevokedAt), endOf(c.scope.ValidUntil, c.scope.RevokedAt)} {
		p.until(moment)
	}
	// 企业到期会截断所有账套覆盖。
	if c.grant.TenantID == int64(t.tenantID) && t.tenant.ExpiredAt != nil {
		p.until(*t.tenant.ExpiredAt)
	}
	return p, p.open()
}

// dayStart 返回业务自然日在账套时区的当日零点，起点含。
func dayStart(day time.Time, loc *time.Location) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
}
