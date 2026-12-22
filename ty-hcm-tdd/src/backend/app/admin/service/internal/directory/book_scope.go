// 服务端使用已解析候选与目录现有规则投影选账摘要，禁止据此执行写操作。
package directory

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmprovision"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"go-wind-admin/pkg/entgo/viewer"
)

// bookSummary 仅保存本次请求可用的管理范围。
type bookSummary struct {
	views map[int64]directoryView // 按账套收窄后的组织映射。
	tree  *orgTree                // 企业当期节点，仅加载组织关系和名称。
	read  bool                    // 组织目录是否开放读取。
}

// BookOptions 不为业务候选推断目录权限，不返回开账核准人或关联用户。
func (s *Store) BookOptions(ctx context.Context, a identity.Actor) ([]*api.BookOption, error) {
	ids := make([]int64, 0, len(a.Books))
	for _, b := range a.Books {
		if b.Admin {
			ids = append(ids, b.ID)
		}
	}
	var summary bookSummary
	if len(ids) > 0 && a.SelectionEnabled {
		err := summary.load(viewer.NewSystemViewerContext(ctx), s.db, a, ids)
		if err != nil && !errors.Is(err, orgactivation.ErrConflict) && !errors.Is(err, ErrConflict) {
			return nil, err
		}
		if err != nil {
			summary = bookSummary{}
		}
	}
	out := make([]*api.BookOption, 0, len(a.Books))
	for _, b := range a.Books {
		out = append(out, summary.option(b))
	}
	return out, nil
}

// load 对未开通、到期未投影的组织不使用过期信息。
func (q *bookSummary) load(ctx context.Context, db *ent.Client, a identity.Actor, ids []int64) error {
	p, err := db.HcmProvision.Query().Where(hcmprovision.TenantID(int64(a.TenantID)), hcmprovision.State("ACTIVE")).Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = orgactivation.Check(ctx, db, a.TenantID); err != nil {
		return err
	}
	codes, err := permissionCatalog(ctx, db)
	if err != nil {
		return err
	}
	q.read = Allowed(catalogCodes(codes), "org", false)
	if !q.read {
		q.views = map[int64]directoryView{}
		return nil
	}
	if err = q.loadTree(ctx, db, a.TenantID); err != nil {
		return err
	}
	if err = q.loadLinks(ctx, db, p, ids); err != nil {
		return err
	}
	return q.shared(ctx, db, a, p.InitialBookID)
}

// loadTree 只取当前组织投影，不读取负责人、电话、路径等受限资料。
func (q *bookSummary) loadTree(ctx context.Context, db *ent.Client, tenant uint32) error {
	now := time.Now()
	rows, err := db.OrgUnit.Query().Where(orgunit.TenantID(tenant), orgunit.DeletedAtIsNil(),
		orgunit.Or(orgunit.StartAtIsNil(), orgunit.StartAtLTE(now)),
		orgunit.Or(orgunit.EndAtIsNil(), orgunit.EndAtGT(now))).
		Select(orgunit.FieldID, orgunit.FieldParentID, orgunit.FieldStatus, orgunit.FieldName).All(ctx)
	if err != nil {
		return err
	}
	q.tree, err = orgBuild(rows)
	return err
}

// loadLinks 只按管理候选批量取当前人力资源映射。
func (q *bookSummary) loadLinks(ctx context.Context, db *ent.Client, p *ent.HcmProvision, ids []int64) error {
	now := time.Now()
	rows, err := db.HcmBookOrg.Query().Where(hcmbookorg.TenantID(p.TenantID), hcmbookorg.BookIDIn(ids...), hcmbookorg.Business("HR"),
		hcmbookorg.ValidFromLTE(now), hcmbookorg.Or(hcmbookorg.ValidUntilIsNil(), hcmbookorg.ValidUntilGT(now))).
		Order(ent.Asc(hcmbookorg.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	q.views = map[int64]directoryView{}
	for _, r := range rows {
		v := q.views[r.BookID]
		v.root = uint32(p.RootOrgID)
		v.links = append(v.links, r)
		q.views[r.BookID] = v
	}
	return nil
}

// shared 企业级配置沿用初始账、覆盖根及全部启用账套的管理资格。
func (q *bookSummary) shared(ctx context.Context, db *ent.Client, a identity.Actor, id int64) error {
	v := q.views[id]
	if !v.coversTree() {
		return nil
	}
	a.BookID = id
	ok, err := allBooks(ctx, db, a)
	v.shared = ok
	q.views[id] = v
	return err
}

// option 任何未核实的映射都不展示局部范围，不把业务资格提升为管理资格。
func (q bookSummary) option(b identity.BookOption) *api.BookOption {
	item := &api.BookOption{Id: strconv.FormatInt(b.ID, 10), Name: b.Name, Admin: b.Admin, ScopeState: "UNAVAILABLE"}
	if !b.Admin || (q.tree == nil && q.views != nil && !q.read) {
		item.ScopeState = "RESTRICTED"
		return item
	}
	v, ok := q.views[b.ID]
	if !ok || q.tree == nil {
		return item
	}
	names := q.names(v)
	if len(names) == 0 {
		return item
	}
	item.OrganizationNames = names
	item.ScopeState = "READY"
	item.EnterpriseManagement = v.shared
	item.Business = "HR"
	return item
}

// names 只显示映射入口名称，不拼接不可见的上级和同级。
func (q bookSummary) names(v directoryView) []string {
	visible := v.visible(q.tree)
	names := []string{}
	for _, r := range v.links {
		id := uint32(r.OrgID)
		if !visible[id] || strings.TrimSpace(q.tree.nodes[id].Name) == "" {
			return nil
		}
		names = append(names, q.tree.nodes[id].Name)
	}
	slices.Sort(names)
	return slices.Compact(names)
}
