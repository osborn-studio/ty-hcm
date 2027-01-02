// 只读树以组织版本和可见范围生成独立结果，不能作为管理写入依据。
package directory

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmprovision"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/pkg/entgo/viewer"
)

// VisibleTree 在同一权限快照中读取可见节点，绝不转发管理接口结果。
func (s *Store) VisibleTree(ctx context.Context, token, day string) (*api.VisibleOrgTree, error) {
	ctx = viewer.NewSystemViewerContext(ctx)
	a, err := s.auth.Resolve(ctx, token)
	if err != nil {
		return nil, err
	}
	if !treeSelected(a) {
		return nil, ErrForbidden
	}
	if err = s.syncTree(ctx, a.TenantID, true); err != nil {
		return nil, err
	}
	return s.readVisible(ctx, a, day)
}

// treeSelected 只有已选定有效账套的会话才能读组织。
func treeSelected(a identity.Actor) bool {
	return a.SelectionEnabled && a.ContextCurrent()
}

// orgReader 所有读权限、日期和节点均限于本次当前账套。
type orgReader struct {
	db    *ent.Client         // 同一事务。
	actor identity.Actor      // 已核准的登录人。
	now   time.Time           // 权限核验时刻。
	scope directoryView       // 账套的当前组织映射。
	out   *api.VisibleOrgTree // 不含任何审批凭据。
}

// read 目录读、读取姓名、读取历史和变更资格分别判定。
func (q *orgReader) read(ctx context.Context, day string) (*api.VisibleOrgTree, error) {
	v, codes, err := resolveView(ctx, q.db, q.actor)
	if err != nil {
		return nil, err
	}
	if !Allowed(codes, "org", false) || len(v.links) == 0 {
		return nil, ErrForbidden
	}
	q.scope = v
	manage := q.actor.Admin && v.shared && Allowed(codes, "org", true)
	q.out = &api.VisibleOrgTree{Limited: !v.shared || !q.actor.Admin, HistoryAllowed: manage, LeadersVisible: Allowed(codes, "user", false), CanManage: manage}
	if err = q.calendar(ctx, day); err != nil {
		return nil, err
	}
	if err = q.populate(ctx); err != nil {
		return nil, err
	}
	return q.names(ctx)
}

// calendar 没有独立历史权限时只接受企业今天，禁止通过日期探测历史。
func (q *orgReader) calendar(ctx context.Context, day string) error {
	p, err := q.db.HcmProvision.Query().Where(hcmprovision.TenantID(int64(q.actor.TenantID)), hcmprovision.State("ACTIVE")).Only(ctx)
	if err != nil {
		return err
	}
	out := q.out
	out.TimeZone = p.TimeZone
	out.Today, err = orgclock.Day(q.now, p.TimeZone)
	if err != nil {
		return ErrConflict
	}
	return q.selectDay(day)
}

// populate 资料尚未接通时由旧目录处理，已接通后不回退到当前组织猜测。
func (q *orgReader) populate(ctx context.Context) error {
	view, err := q.nodes(ctx)
	if err != nil || view == nil {
		return err
	}
	q.out.Managed = true
	return q.fillVisible(ctx, view)
}

// nodes 观察日有效的组织版本。企业还没有登记过版本时返回空值，由调用方决定怎样处理。
func (q *orgReader) nodes(ctx context.Context) (map[uint32]orgperiod.Node, error) {
	records, err := q.db.HcmOrgVersion.Query().Where(hcmorgversion.TenantID(int64(q.actor.TenantID))).All(ctx)
	if err != nil || len(records) == 0 {
		return nil, err
	}
	rows := make([]orgperiod.Node, 0, len(records))
	for _, r := range records {
		rows = append(rows, orgactivation.Node(r))
	}
	// 账套的起点组织在观察日不存在时，按没有找到处理。
	view, err := orgperiod.At(rows, q.scope.root, q.out.Day)
	if errors.Is(err, orgperiod.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, ErrConflict
	}
	return view, nil
}

// visibleSnapshots 只复制可见字段，合并目标、上级、品牌与负责人分别裁剪。
func visibleSnapshots(view map[uint32]orgperiod.Node, allowed map[uint32]bool, leaders bool) []*api.OrgSnapshot {
	brands := map[string]bool{}
	for id, n := range view {
		if allowed[id] && n.Kind == "BRAND" {
			brands[n.Brand] = true
		}
	}
	out := []*api.OrgSnapshot{}
	for _, id := range slices.Sorted(maps.Keys(view)) {
		if !allowed[id] {
			continue
		}
		n := redactNode(view[id], allowed, brands, leaders)
		out = append(out, &api.OrgSnapshot{Node: orgItemAt(n), Kind: n.Kind, Brand: n.Brand, From: n.From, Until: n.Until,
			PathName: visiblePath(view, allowed, id), MergeId: n.MergeID})
	}
	return out
}

// visiblePath 隐藏上级时停在获权边界，禁止返回原路径和祖先标识。
func visiblePath(view map[uint32]orgperiod.Node, allowed map[uint32]bool, id uint32) string {
	var names []string
	for id != 0 && allowed[id] && len(names) < len(view) {
		names = append(names, view[id].Name)
		id = view[id].ParentID
	}
	slices.Reverse(names)
	return strings.Join(names, " / ")
}

// readVisible 在只读事务中核对同一会话的选择代次。
func (s *Store) readVisible(ctx context.Context, a identity.Actor, day string) (*api.VisibleOrgTree, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(tx.Rollback)
	return visibleAt(ctx, tx.Client(), a, day)
}

// visibleAt 在调用方给出的只读快照里取可见组织，读完再核一次选账，网页和 AI 只读接口共用。
func visibleAt(ctx context.Context, db *ent.Client, a identity.Actor, day string) (*api.VisibleOrgTree, error) {
	q := orgReader{db: db, actor: a, now: time.Now()}
	result, err := q.read(ctx, day)
	if !a.ContextCurrent() {
		return nil, ErrForbidden
	}
	return result, err
}

// names 只有获权时才批量补负责人。
func (q *orgReader) names(ctx context.Context) (*api.VisibleOrgTree, error) {
	var err error
	if q.out.LeadersVisible {
		err = snapshotLeaders(ctx, q.db, q.actor.TenantID, q.out.Items)
	}
	return q.out, err
}

// selectDay 按当地日区分当前和历史操作。
func (q *orgReader) selectDay(day string) error {
	out := q.out
	var err error
	if day == "" {
		day = out.Today
	}
	if day != out.Today && !out.HistoryAllowed {
		return ErrForbidden
	}
	if _, err = orgclock.Start(day, out.TimeZone); err != nil {
		return ErrInvalid
	}
	out.Day = day
	out.CanManage = out.CanManage && day == out.Today
	return nil
}

// fillVisible 只为可见范围建立前端记录。
func (q *orgReader) fillVisible(ctx context.Context, view map[uint32]orgperiod.Node) error {
	visible, err := q.permitted(ctx, view)
	if err != nil {
		return err
	}
	q.out.Items = visibleSnapshots(view, visible, q.out.LeadersVisible)
	return nil
}

// redactNode 不返回无权的关联标识。
func redactNode(n orgperiod.Node, allowed map[uint32]bool, brands map[string]bool, leaders bool) orgperiod.Node {
	if !allowed[n.ParentID] {
		n.ParentID = 0
	}
	if !allowed[n.MergeID] {
		n.MergeID = 0
	}
	if !leaders {
		n.LeaderID = 0
	}
	if !brands[n.Brand] {
		n.Brand = ""
	}
	return n
}
