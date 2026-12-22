package scopeproof

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopelimit"
	"go-wind-admin/pkg/entgo/viewer"
)

// Inspection 是一个人的范围判定，不带可替换的会话。
type Inspection struct {
	Rows   []Row   // 独立可用来源
	denied blocked // 当前适用拒绝
}

// Denied 检查相同操作及完整范围，不能拿同名对象跨项目匹配。
func (i Inspection) Denied(c scopecatalog.Catalog, itemID, objectID string) bool {
	for _, it := range c.Items {
		if it.ID != itemID {
			continue
		}
		for _, o := range it.Objects {
			if o.ID == objectID {
				g := &ent.HcmGrant{ResourceCode: it.Resource, ActionCode: it.Action}
				return i.denied.matches(g, scopelimit.Object{Kind: o.Kind, Key: o.Key, Group: o.Group})
			}
		}
	}
	return false
}

// Inspect 当前人与授权模拟均只消费本事务已核准的同一目录快照。
func Inspect(ctx context.Context, db *ent.Client, k Key, cat scopecatalog.Catalog) (Inspection, error) {
	if ctx == nil || db == nil || cat.TenantID != k.TenantID || cat.BookID != fmt.Sprint(k.BookID) || k.BookID <= 0 || k.Choice != nil && !k.Choice.Current(k.BookID) {
		return Inspection{}, roles.ErrForbidden
	}
	s, err := subject(viewer.NewSystemViewerContext(ctx), db, k)
	if err != nil || s == nil {
		return Inspection{}, err
	}
	return s.inspect(cat)
}

// inspect 与本人范围接口共用组织历史、审批版本、角色和个人直授。
func (s *reader) inspect(cat scopecatalog.Catalog) (Inspection, error) {
	if err := s.loadOrganizations([]int64{s.book.ID}); err != nil {
		return Inspection{}, err
	}
	allowed, err := s.permissions(s.organizations.Catalog(cat))
	if err != nil {
		return Inspection{}, err
	}
	result := Inspection{denied: s.denied}
	if len(allowed) > 0 || len(s.personal) > 0 {
		result.Rows, err = s.rows(allowed)
	}
	return result, err
}
