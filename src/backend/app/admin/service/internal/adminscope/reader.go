// 证据读取：每次调用按主体批量加载，禁止循环查库。
package adminscope

import (
	"context"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/grantbasis"
)

// chain 是一条落在同一启用账套上的完整允许证据及其实际最早结束时刻。
type chain struct {
	book  *ent.HcmBook // 账套
	until time.Time    // 实际最早结束时刻
}

// reader 是一次读取内批量加载的证据，查询只按主体精确过滤。
type reader struct {
	db          *ent.Client                  // 调用方提供的客户端，通常为事务客户端
	subject     Subject                      // 已核验主体
	at          time.Time                    // 核验时刻
	binding     int64                        // 账号当前人员关联，未绑定为零
	permission  uint32                       // 真实有效的权限目录标识
	menu        uint32                       // 真实有效的菜单目录标识
	assignments map[int64]*ent.HcmAssignment // 当前有效的分配
	grants      map[int64]*ent.HcmGrant      // 当前有效的管理授权，含显式拒绝
	books       map[int64]*ent.HcmBook       // 本企业的启用账套
	chains      []chain                      // 同账套上的完整允许证据
}

// rows 是可批量执行的 Ent 查询。
type rows[T any] interface {
	All(context.Context) ([]T, error)
}

// step 是一个读取步骤；返回 true 表示证据已不足，后续步骤不再查库。
type step func(context.Context) (bool, error)

// summary 汇总同一账套的多条证据：记录首次出现的顺序并保留最晚的结束时刻。
type summary struct {
	latest map[int64]time.Time // 账套标识到最晚结束时刻
	order  []int64             // 账套首次出现的顺序
}

// run 批量加载证据后逐账套判定，读取失败时包装为受控错误并保留底层原因。
func (r *reader) run(ctx context.Context) ([]Book, error) {
	// 读取失败不返回部分结果。
	if err := r.load(ctx); err != nil {
		return nil, &fault{cause: err}
	}
	return r.resolve(), nil
}

// steps 是固定的读取步骤，各步只执行次数固定的批量查询，不随数据行数增加查询。
func (r *reader) steps() []step {
	return []step{
		r.loadBinding, r.loadAssignments, r.loadCatalog, r.loadRelations, r.loadGrants, r.loadBooks, r.loadScopes,
	}
}

// load 依次执行读取步骤；某步表示证据不足或读取失败即停止。
func (r *reader) load(ctx context.Context) error {
	// 固定步骤各执行一次，不做逐行查询。
	for _, step := range r.steps() {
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

// loadBinding 读取账号在核验时刻已经开始的当前人员关联；未绑定为零，多条时不擅自选取。
func (r *reader) loadBinding(ctx context.Context) (bool, error) {
	q := r.db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserIDEQ(int64(r.subject.UserID)),
		hcmpersonbinding.EndedAtIsNil()).Limit(2)
	current, err := collect(ctx, q, bindingID, r.started)
	// 关联读取失败不得退回历史关联。
	if err != nil {
		return true, err
	}
	// 当前关联不唯一时无法确定身份。
	if len(current) > 1 {
		return true, nil
	}
	// 未绑定人员沿用无关联的初始化分配。
	for id := range current {
		r.binding = id
	}
	return false, nil
}

// started 关联必须在核验时刻之前已经开始。
func (r *reader) started(b *ent.HcmPersonBinding) bool {
	return !r.at.Before(b.BoundAt)
}

// bindingID 返回人员关联标识。
func bindingID(b *ent.HcmPersonBinding) int64 { return b.ID }

// loadAssignments 只取本企业、本成员以当前角色且与当前人员关联相符的分配。
func (r *reader) loadAssignments(ctx context.Context) (bool, error) {
	q := r.db.HcmAssignment.Query().Where(grantbasis.Allowed(grantbasis.Assignment, r.at), hcmassignment.TenantIDEQ(int64(r.subject.TenantID)),
		hcmassignment.MembershipIDEQ(int64(r.subject.MembershipID)), hcmassignment.RoleIDEQ(int64(r.subject.RoleID)))
	var err error
	// 只保留固定到当前人员关联且时段有效的分配。
	if r.assignments, err = collect(ctx, q, assignmentID, r.validAssignment); err != nil {
		return true, err
	}
	return len(r.assignments) == 0, nil
}

// assignmentID 返回分配标识。
func assignmentID(a *ent.HcmAssignment) int64 { return a.ID }

// validAssignment 分配须固定到当前人员关联且时段有效。
func (r *reader) validAssignment(a *ent.HcmAssignment) bool {
	return r.fixed(a) && live(a.ValidFrom, a.ValidUntil, a.RevokedAt, r.at)
}

// fixed 分配固定的人员关联必须等于账号当前关联。
func (r *reader) fixed(a *ent.HcmAssignment) bool {
	// 已绑定账号不再适用无关联的分配，也不沿用换绑前的旧分配。
	if r.binding != 0 {
		return a.BindingID != nil && *a.BindingID == r.binding
	}
	// 账号当前没有人员关联时，只接受未固定关联的分配。
	return a.BindingID == nil
}

// loadGrants 只取这些账套上属于当前角色的管理规则授权。
func (r *reader) loadGrants(ctx context.Context) (bool, error) {
	q := r.db.HcmGrant.Query().Where(hcmgrant.TenantIDEQ(int64(r.subject.TenantID)), hcmgrant.RoleIDEQ(int64(r.subject.RoleID)),
		hcmgrant.BookIDIn(r.bookIDs()...), hcmgrant.RuleKeyEQ(ruleKey), hcmgrant.ResourceCodeEQ(resourceCode),
		hcmgrant.ActionCodeEQ(actionCode))
	var err error
	// 只保留时段有效、引用真实目录、形态固定且上限含所在账套的授权修订。
	if r.grants, err = collect(ctx, q, grantID, r.validGrant); err != nil {
		return true, err
	}
	return len(r.grants) == 0, nil
}

// grantID 返回授权标识。
func grantID(g *ent.HcmGrant) int64 { return g.ID }

// loadBooks 只取本企业处于启用状态的账套。
func (r *reader) loadBooks(ctx context.Context) (bool, error) {
	q := r.db.HcmBook.Query().Where(hcmbook.TenantIDEQ(int64(r.subject.TenantID)), hcmbook.StatusEQ(bookEnabled),
		hcmbook.IDIn(r.bookIDs()...))
	var err error
	// 保留分配所在的启用账套。
	if r.books, err = collect(ctx, q, bookID, enabled); err != nil {
		return true, err
	}
	return len(r.books) == 0, nil
}

// bookID 返回账套标识。
func bookID(b *ent.HcmBook) int64 { return b.ID }

// enabled 账套状态已在查询条件中限制，这里全部保留。
func enabled(*ent.HcmBook) bool { return true }

// bookIDs 返回分配所在的账套标识。
func (r *reader) bookIDs() []int64 {
	ids := make([]int64, 0, len(r.assignments))
	// 逐条收集分配所属账套。
	for _, a := range r.assignments {
		ids = append(ids, a.BookID)
	}
	return ids
}

// loadScopes 只取挂接在本主体分配和授权上的成员范围，并拼成同账套的完整证据。
func (r *reader) loadScopes(ctx context.Context) (bool, error) {
	items, err := r.scopeQuery().All(ctx)
	// 成员范围读取失败不得返回部分结果。
	if err != nil {
		return true, err
	}
	// 逐条把成员范围与同账套的分配、允许授权拼成完整证据。
	for _, sc := range items {
		// 形态、时段、挂接、业务日任一不成立都没有完整证据。
		if c, ok := r.link(sc); ok {
			r.chains = append(r.chains, c)
		}
	}
	return len(r.chains) == 0, nil
}

// scopeQuery 按企业、角色、账套及本主体的分配和授权限定成员范围。
func (r *reader) scopeQuery() *ent.HcmMemberScopeQuery {
	return r.db.HcmMemberScope.Query().Where(hcmmemberscope.TenantIDEQ(int64(r.subject.TenantID)),
		hcmmemberscope.RoleIDEQ(int64(r.subject.RoleID)), hcmmemberscope.BookIDIn(r.bookIDs()...),
		hcmmemberscope.AssignmentIDIn(keys(r.assignments)...), hcmmemberscope.GrantIDIn(keys(r.grants)...))
}

// link 把成员范围与同一账套上的分配、允许授权和启用账套拼成完整证据。
func (r *reader) link(sc *ent.HcmMemberScope) (chain, bool) {
	a, g, b := r.assignments[sc.AssignmentID], r.grants[sc.GrantID], r.books[sc.BookID]
	// 成员范围须恰为账套本身且时段有效，分配、授权和账套须同时落在同一账套。
	if !managed(sc) || !live(sc.ValidFrom, sc.ValidUntil, sc.RevokedAt, r.at) || !together(a, g, b) {
		return chain{}, false
	}
	return r.chainEnd(sc, a, g, b)
}

// together 分配、允许授权和启用账套必须同时存在，且都落在同一账套，禁止跨账套拼接。
func together(a *ent.HcmAssignment, g *ent.HcmGrant, b *ent.HcmBook) bool {
	return a != nil && g != nil && g.Effect == effectAllow && b != nil && a.BookID == b.ID && g.BookID == b.ID
}

// chainEnd 按账套时区核对业务日后，取分配、授权、成员范围和业务日中最早的实际结束时刻。
func (r *reader) chainEnd(sc *ent.HcmMemberScope, a *ent.HcmAssignment, g *ent.HcmGrant, b *ent.HcmBook) (chain, bool) {
	loc, ok := zone(b)
	// 账套时区不是可识别的 IANA 名称时不能判定业务日。
	if !ok {
		return chain{}, false
	}
	// 核验时刻所属自然日必须落在成员范围的起止业务日之间。
	if !dated(sc, calendar(r.at.In(loc))) {
		return chain{}, false
	}
	// 三段实际结束与末个业务日的次日零点取最早。
	ends := []time.Time{endOf(a.ValidUntil, a.RevokedAt), endOf(g.ValidUntil, g.RevokedAt),
		endOf(sc.ValidUntil, sc.RevokedAt), nextDay(sc.DateTo, loc)}
	return chain{book: b, until: earliest(ends...)}, true
}

// keys 返回索引中的全部标识。
func keys[T any](index map[int64]T) []int64 {
	ids := make([]int64, 0, len(index))
	// 逐项收集标识。
	for id := range index {
		ids = append(ids, id)
	}
	return ids
}

// collect 执行一次批量查询，只保留符合条件的行并按标识建立索引。
func collect[T any](ctx context.Context, q rows[T], key func(T) int64, keep func(T) bool) (map[int64]T, error) {
	items, err := q.All(ctx)
	// 查询失败不得返回部分结果。
	if err != nil {
		return nil, err
	}
	index := make(map[int64]T, len(items))
	// 只保留仍然有效的行。
	for _, item := range items {
		// 不符合条件的行直接丢弃。
		if keep(item) {
			index[key(item)] = item
		}
	}
	return index, nil
}

// resolve 先排除命中显式拒绝的账套，再把同一账套的多条完整证据合并为最晚的实际结束时刻。
func (r *reader) resolve() []Book {
	s := summary{latest: make(map[int64]time.Time, len(r.chains))}
	// 逐条汇总未被显式拒绝的完整证据。
	for _, c := range r.chains {
		// 命中显式拒绝的账套直接丢弃。
		if !r.denied(c.book.ID) {
			s.add(c)
		}
	}
	// 多条证据按账套标识升序输出。
	slices.Sort(s.order)
	return r.output(s)
}

// add 吸收一条完整证据；任一证据仍有效即可继续管理，因此保留较晚的结束时刻。
func (s *summary) add(c chain) {
	// 首次出现的账套记录输出顺序。
	if _, seen := s.latest[c.book.ID]; !seen {
		s.order = append(s.order, c.book.ID)
	}
	// 只保留较晚的结束时刻。
	if prev, ok := s.latest[c.book.ID]; !ok || c.until.After(prev) {
		s.latest[c.book.ID] = c.until
	}
}

// output 按给定顺序输出账套及其结束时刻。
func (r *reader) output(s summary) []Book {
	out := make([]Book, 0, len(s.order))
	// 逐个账套生成结果。
	for _, id := range s.order {
		b := r.books[id]
		out = append(out, Book{ID: b.ID, Code: b.Code, Name: b.Name, Until: s.latest[id]})
	}
	return out
}

// denied 判断本角色在该账套上是否有有效的显式拒绝，拒绝优先于任何允许。
func (r *reader) denied(book int64) bool {
	// 逐条核对本角色的拒绝授权。
	for _, g := range r.grants {
		// 拒绝不要求成员范围或菜单开启。
		if g.Effect == effectDeny && g.BookID == book {
			return true
		}
	}
	return false
}
