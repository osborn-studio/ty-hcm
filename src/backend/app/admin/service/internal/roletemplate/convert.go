// 转授边界只按稳定键、目录版本、对象和截止时刻判定。
package roletemplate

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/rolepolicy"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"maps"
	"slices"
	"strconv"
	"time"
)

// key 保证同一业务项不能从不同账套拼接范围。
type key struct {
	book int64  // 账套稳定编号
	item string // 权限项编号
}

// parseRules 重复事项和对象均拒绝，避免预览和落库理解不一致。
func parseRules(in []*api.TemplateRule) ([]rolepolicy.Rule, error) {
	out := make([]rolepolicy.Rule, 0, len(in))
	seen := map[key]bool{}
	for _, r := range in {
		id, err := strconv.ParseInt(r.GetBookId(), 10, 64)
		if err != nil || id <= 0 || strconv.FormatInt(id, 10) != r.BookId {
			return nil, roles.ErrInvalid
		}
		until, err := time.Parse(time.RFC3339Nano, r.Until)
		k := key{id, r.ItemId}
		if err != nil || r.ItemId == "" || r.SourceVersion == "" || seen[k] || !validObjects(r.ObjectIds) {
			return nil, roles.ErrInvalid
		}
		seen[k] = true
		out = append(out, rolepolicy.Rule{BookID: id, ItemID: r.ItemId, SourceVersion: r.SourceVersion, ObjectIDs: slices.Clone(r.ObjectIds), Until: until.UTC()})
	}
	return out, nil
}

// validObjects 角色范围必须指定不重复的真实对象。
func validObjects(ids []string) bool {
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			return false
		}
		seen[id] = true
	}
	return len(ids) > 0
}

// subsetOf 复制只能缩短期限并收窄对应业务项的对象，不能加项。
func subsetOf(desired, source []rolepolicy.Rule) bool {
	allowed := map[key]rolepolicy.Rule{}
	for _, r := range source {
		allowed[key{r.BookID, r.ItemID}] = r
	}
	for _, r := range desired {
		limit, ok := allowed[key{r.BookID, r.ItemID}]
		if !ok || r.SourceVersion != limit.SourceVersion || r.Until.After(limit.Until) {
			return false
		}
		for _, id := range r.ObjectIDs {
			if !slices.Contains(limit.ObjectIDs, id) {
				return false
			}
		}
	}
	return true
}

// wireRules 保留大整数和实际生效时刻。
func wireRules(rows []rolepolicy.Rule) []*api.TemplateRule {
	var out []*api.TemplateRule
	for _, r := range rows {
		out = append(out, &api.TemplateRule{BookId: strconv.FormatInt(r.BookID, 10), ItemId: r.ItemID,
			SourceVersion: r.SourceVersion, ObjectIds: slices.Clone(r.ObjectIDs), Until: r.Until.UTC().Format(time.RFC3339Nano)})
	}
	return out
}

// catalogs 只投影界面用的业务项和对象。
func catalogs(rows []rolepolicy.Catalog) []*api.TemplateCatalog {
	var out []*api.TemplateCatalog
	for _, r := range rows {
		c := Catalog(scopecatalog.Catalog{BookID: strconv.FormatInt(r.BookID, 10), Version: r.SourceVersion, Items: r.Items})
		if c == nil {
			return nil
		}
		out = append(out, c)
	}
	return out
}

// Catalog 只接受完成企业和授权复核的目录，供角色模板及个人直授共用对外投影。
func Catalog(source scopecatalog.Catalog) *api.TemplateCatalog {
	c := &api.TemplateCatalog{BookId: source.BookID, SourceVersion: source.Version}
	for _, item := range source.Items {
		entry := templateItem(item)
		if entry == nil {
			return nil
		}
		c.Items = append(c.Items, entry)
	}
	return c
}

// templateItem 以稳定顺序展示完整核准条件，指定人员只下发核准对象编号和展示名。
func templateItem(item scopecatalog.Item) *api.TemplateItem {
	p, err := scopecatalog.NormalizeProfile(item.Profile)
	if err != nil {
		return nil
	}
	out := &api.TemplateItem{Id: item.ID, Name: item.Name, Resource: item.Resource, Action: item.Action, States: p.States, Flow: p.Flow, Node: p.Node}
	// 不传输原始人员键、核准人或内部权限投影编号。
	for _, name := range slices.Sorted(maps.Keys(p.Fields)) {
		out.Fields = append(out.Fields, &api.TemplateField{Name: name, Uses: p.Fields[name]})
	}
	for _, obj := range item.Objects {
		out.Objects = append(out.Objects, &api.TemplateObject{Id: obj.ID, Name: obj.Name, Kind: obj.Kind, Group: obj.Group})
	}
	return out
}
