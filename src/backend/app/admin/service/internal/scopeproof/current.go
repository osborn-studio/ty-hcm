// 当前成员的企业身份由调用方从已登录会话取得，浏览器不提供业务范围。
package scopeproof

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	// 统一处理切换期间权限已失效的读取。
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopelimit"
	"go-wind-admin/pkg/entgo/viewer"
)

// Row 是当前时刻和账套当日的一条独立数据范围，并非业务执行授权。
type Row struct {
	AssignmentID int64     // 角色分配原件，仅用于判断多个对象是否属于同一分配
	DirectID     int64     // 直授原件标识
	GrantID      int64     // 角色授权修订标识
	First        string    // 首个业务日
	Last         string    // 末个业务日
	BookID       int64     // 唯一账套
	RoleID       int64     // 平台角色
	ItemID       string    // 核准事项标识
	ItemName     string    // 核准事项名称
	RoleName     string    // 当前角色名称
	ObjectID     string    // 目录叶级对象标识
	ObjectName   string    // 目录显示名称
	Kind         string    // 稳定对象类型
	Key          string    // 业务对象键
	Group        string    // 附带工资组限制
	Until        time.Time // 当前条件最早失效时刻
}

// Current 仅用当前成员的账号和会话版本查询，同一调用须使用只读事务客户端。
func Current(ctx context.Context, db *ent.Client, k Key) ([]Row, error) {
	if k.Choice != nil && !k.Choice.Current(k.BookID) {
		return nil, roles.ErrForbidden
	}
	rows, err := readCurrent(ctx, db, k)
	// 事务查询期间被切走或撤销时，丢弃本次结果。
	if k.Choice != nil && !k.Choice.Current(k.BookID) {
		return nil, roles.ErrForbidden
	}
	return rows, err
}

// readCurrent 按当前身份重新核验目标账套的完整授权。
func readCurrent(ctx context.Context, db *ent.Client, k Key) ([]Row, error) {
	if ctx == nil || db == nil {
		return nil, errors.New("成员范围读取缺少事务上下文")
	}
	s, err := subject(viewer.NewSystemViewerContext(ctx), db, k)
	if err != nil || s == nil {
		return nil, err
	}
	// 服务端目录失效或来源版本变化时，不能沿用旧范围。
	cat, err := scopecatalog.Load(k.TenantID, s.book.ID)
	if err != nil || len(cat.Items) == 0 {
		return nil, err
	}
	result, err := s.inspect(cat)
	return result.Rows, err
}

// rows 按当前分配一次查询。失效或陌生修订不提供范围。
func (s *reader) rows(allowed map[int64]permission) ([]Row, error) {
	scopes, err := s.scopeRows(s.book.ID)
	if err != nil {
		return nil, err
	}
	// 只输出通过全部复核的当前数据边界。
	out := slices.Clone(s.personal)
	for _, sc := range scopes {
		if row, ok := s.row(sc, allowed[sc.GrantID]); ok {
			out = append(out, row)
		}
	}
	slices.SortFunc(out, rowOrder)
	return out, nil
}

// rowOrder 保持角色、事项和叶级范围的稳定展示顺序。
func rowOrder(x, y Row) int {
	return cmp.Or(cmp.Compare(x.RoleID, y.RoleID), cmp.Compare(x.ItemID, y.ItemID), cmp.Compare(x.ObjectID, y.ObjectID))
}

// row 用一个完整的已核准条件与同一角色授权取交集，不能拼接门店和工资组。
func (s *reader) row(sc *ent.HcmMemberScope, p permission) (Row, bool) {
	if p.grant == nil || sc.IncludeChildren {
		return Row{}, false
	}
	end, ok := s.deadline(sc, p.grant)
	if !ok {
		return Row{}, false
	}
	// 本人同样需要在核准目录中，且当前分配已经核对过唯一绑定。
	k := scopelimit.Object{Kind: sc.ScopeKind, Key: sc.ScopeKey, Source: sc.SourceVersion}
	if sc.GroupKey != nil {
		k.Group = *sc.GroupKey
	}
	o, ok := p.objects[k]
	if !ok {
		return Row{}, false
	}
	return Row{BookID: s.book.ID, AssignmentID: sc.AssignmentID, GrantID: sc.GrantID, First: sc.DateFrom.Format(time.DateOnly), Last: sc.DateTo.Format(time.DateOnly), RoleID: sc.RoleID, RoleName: s.roleNames[sc.RoleID], ItemID: p.item.ID, ItemName: p.item.Name,
		ObjectID: o.ID, ObjectName: o.Name, Kind: o.Kind, Key: o.Key, Group: o.Group, Until: end.UTC()}, true
}

// scopeRows 在当前事务中批量取有效的成员范围，调用者逐项核对所属账套。
func (s *reader) scopeRows(books ...int64) ([]*ent.HcmMemberScope, error) {
	if len(s.assignments) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, len(s.assignments))
	for id := range s.assignments {
		ids = append(ids, id)
	}
	return s.db.HcmMemberScope.Query().Where(grantbasis.Allowed(grantbasis.Scope, s.k.At), hcmmemberscope.TenantID(int64(s.k.TenantID)),
		hcmmemberscope.BookIDIn(books...), hcmmemberscope.AssignmentIDIn(ids...), hcmmemberscope.ValidFromLTE(s.k.At),
		hcmmemberscope.ValidUntilGT(s.k.At), hcmmemberscope.Or(hcmmemberscope.RevokedAtIsNil(), hcmmemberscope.RevokedAtGT(s.k.At))).All(s.ctx)
}
