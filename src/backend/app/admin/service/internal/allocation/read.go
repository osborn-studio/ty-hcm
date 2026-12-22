// 读取和确认复用同一套管理身份、账套与转授权核验。
package allocation

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accountdirectory"

	// 业务读取在同一事务视图内完成。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/orgscope"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"go-wind-admin/app/admin/service/internal/scopeview"
	"go-wind-admin/pkg/entgo/viewer"
)

// Store 由 Wire 注入，暂存未确认的冻结输入。
type Store struct {
	db     *ent.Client        // 共用数据源
	access *roles.Store       // 统一管理资格
	mu     sync.Mutex         // 仅保护预览
	drafts map[[32]byte]draft // 只保存票据摘要
}

// New 预览随进程结束而失效。
func New(db *ent.Client, access *roles.Store) *Store {
	return &Store{db: db, access: access, drafts: make(map[[32]byte]draft)}
}

// operation 不跨请求复用任何授权结果。
type operation struct {
	ctx      context.Context // 本次受控查询
	tx       *ent.Tx         // 业务与审计的共同事务
	actor    roles.Actor     // 登录态身份
	guard    int64           // 企业版本
	decision                 // 真实管理对象
}

// within 管理范围失效后不得利用旧预览继续提交。
func (s *Store) within(ctx context.Context, a roles.Actor, op roles.AccountOperation, run func(*operation) error) error {
	op.Run = func(ctx context.Context, tx *ent.Tx, v roles.AccountSnapshot) error {
		x := &operation{ctx: viewer.NewSystemViewerContext(ctx), tx: tx, actor: a, guard: v.Guard}
		x.now = v.Now
		if err := x.authorize(); err != nil {
			return err
		}
		return run(x)
	}
	return s.access.WithAccounts(ctx, a, op)
}

// authorize 平台管理资格不等于可转授权，核准身份与已绑定人员须相符。
func (x *operation) authorize() error {
	a := x.actor
	cat, err := scopecatalog.Load(a.TenantID, a.BookID)
	if err != nil {
		return err
	}
	key := cat.ManagerKey(a.UserID)
	if key == "" {
		return roles.ErrForbidden
	}
	if err = x.managerBinding(key); err != nil {
		return err
	}
	// 受控目录只能在企业现有组织中选取本账套可用的对象。
	q := orgscope.Query{TenantID: a.TenantID, At: x.now, Books: []int64{a.BookID}}
	x.organizations, err = orgscope.Load(x.ctx, x.tx.Client(), q)
	if err != nil {
		return err
	}
	x.catalog = x.organizations.Catalog(cat)
	return x.bookZone()
}

// bookZone 业务日期仍由当前账套的时区解释，不能替代企业组织时区。
func (x *operation) bookZone() error {
	a := x.actor
	book, err := x.tx.HcmBook.Get(x.ctx, a.BookID)
	if err != nil {
		return err
	}
	x.zone, err = time.LoadLocation(book.TimeZone)
	return err
}

// managerBinding 对已绑定的管理人逐一比对目录核准的自然人。
func (x *operation) managerBinding(key string) error {
	rows, err := x.tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(x.actor.UserID)),
		hcmpersonbinding.EndedAtIsNil(), hcmpersonbinding.BoundAtLTE(x.now)).Limit(2).All(x.ctx)
	if err != nil {
		return err
	}
	if len(rows) > 1 || len(rows) == 1 && rows[0].PersonKey != key {
		return roles.ErrForbidden
	}
	return nil
}

// targetAccount 复用账号目录的账套隔离和当前主成员校验。
func (x *operation) targetAccount(id uint32) error {
	if id == 0 {
		return nil
	}
	scope := accountdirectory.Scope{TenantID: x.actor.TenantID, BookID: x.actor.BookID, At: x.now, Shared: x.actor.RequireShared}
	row, err := accountdirectory.One(x.ctx, x.tx.Client(), scope, id)
	if errors.Is(err, accountdirectory.ErrNotFound) {
		return roles.ErrNotFound
	}
	if err != nil {
		return err
	}
	// 没有有效人员绑定的账号不可办理业务范围。
	if row.Status != "NORMAL" || row.PersonKey == "" || row.BindingID <= 0 {
		return roles.ErrForbidden
	}
	x.target = row
	return nil
}

// load 角色层不传账号，成员层不能手填成员关系。
func (x *operation) load(role, user uint32) error {
	if role == 0 {
		return roles.ErrInvalid
	}
	if err := x.targetAccount(user); err != nil {
		return err
	}
	q := scopeview.Query{TenantID: int64(x.actor.TenantID), BookID: x.actor.BookID, RoleID: int64(role),
		MemberID: int64(x.target.MembershipID), BindingID: x.target.BindingID, At: x.now, Catalog: x.catalog, Organizations: x.organizations}
	var err error
	x.view, err = scopeview.Load(x.ctx, x.tx.Client(), q)
	return err
}

// Read 返回同一快照的角色或成员配置。
func (s *Store) Read(ctx context.Context, a roles.Actor, q *api.AllocationQuery) (*api.AllocationView, error) {
	var out *api.AllocationView
	err := s.within(ctx, a, roles.AccountOperation{}, func(x *operation) error {
		if q == nil {
			return roles.ErrInvalid
		}
		// 先复验角色、绑定及候选，再构建可见结果。
		if err := x.load(q.RoleId, q.UserId); err != nil {
			return err
		}
		out = x.response(q)
		// 仅在当前账套内核验完目标和角色后提供同一次判定依据。
		if x.actor.SelectionEnabled {
			out.Context = readContext(x.actor.BookID, x.zone.String(), x.now)
		}
		return nil
	})
	return out, err
}

// readContext 仅投影当前事务已核验的账套日历和判定时刻。
func readContext(book int64, zone string, at time.Time) *api.ScopeContext {
	return &api.ScopeContext{BookId: strconv.FormatInt(book, 10), TimeZone: zone, EvaluatedAt: moment(at)}
}

// moment 未设置时不返回零时刻。
func moment(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// response 不回传管理人目录或人员核准材料。
func (x *operation) response(q *api.AllocationQuery) *api.AllocationView {
	v := x.view
	r := &api.AllocationView{RoleId: q.RoleId, UserId: q.UserId, GuardVersion: x.guard, RoleName: v.RoleName,
		Assigned: v.Assigned, From: moment(v.From), Until: moment(v.Until), SourceVersion: x.catalog.Version}
	for n, it := range x.catalog.Items {
		entry := v.Items[n]
		item := &api.ScopeItem{Id: it.ID, Name: it.Name, Limit: entry.Limit, Selected: entry.Selected, Until: moment(entry.Until),
			Usable: entry.Usable, DateFrom: entry.DateFrom, DateTo: entry.DateTo}
		for _, o := range it.Objects {
			item.Objects = append(item.Objects, &api.ScopeObject{Id: o.ID, Name: o.Name, Kind: o.Kind, Key: o.Key, Group: o.Group})
		}
		r.Items = append(r.Items, item)
	}
	return r
}

// Mine 只投影身份层同一只读事务内已核实的本人范围。
func (s *Store) Mine(snapshot scopeproof.Personal) *api.PersonalScopes {
	rows := snapshot.Rows
	out := &api.PersonalScopes{Total: int64(len(rows))}
	// 旧装配不返回账套上下文。
	if snapshot.BookID != 0 {
		out.Context = readContext(snapshot.BookID, snapshot.Zone, snapshot.At)
	}
	// 只返回已证明有效的个人授权。
	for _, r := range rows {
		item := &api.PersonalScope{RoleId: r.RoleID, RoleName: r.RoleName, ItemId: r.ItemID,
			ItemName: r.ItemName, ObjectId: r.ObjectID, ObjectName: r.ObjectName, Kind: r.Kind, Key: r.Key, Group: r.Group, Until: moment(r.Until)}
		// 业务日期仅随选账装配输出。
		if out.Context != nil {
			item.DateFrom, item.DateTo = r.First, r.Last
		}
		out.Items = append(out.Items, item)
	}
	return out
}
