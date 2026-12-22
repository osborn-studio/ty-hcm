// 统一判定只接受当前人员的已复验授权行，任何条件都不得从另一项上借用。
package accesscase

import (
	"strconv"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// target 一次判定唯一匹配的原子事项和完整对象条件。
type target struct {
	item    scopecatalog.Item    // 菜单资源及动作
	obj     scopecatalog.Object  // 业务对象和附带工资组
	profile scopecatalog.Profile // 此事项所核准的用途与流程
}

// Decide 实际访问和模拟使用同一权限判定，外层负责身份复核与审计。
func (c Case) Decide(in Input) *api.AccessDecision {
	out := &api.AccessDecision{At: in.At.UTC().Format(time.RFC3339Nano), Reason: policy.ReasonInvalidRequest}
	if !c.valid() || in.At.IsZero() || in.MemberID <= 0 || !clean(in.Person, 64) {
		return out
	}
	// 已核实的显式拒绝独立于允许行，授权行为空也不能覆盖拒绝。
	if in.Denied {
		out.Reason = policy.ReasonExplicitDeny
		return out
	}
	out.Reason = policy.ReasonNoCompleteGrant
	business, ok := c.find(in.Catalog)
	if !ok || !business.owns(c, in.Person) {
		return out
	}
	return business.check(c, in, out)
}

// find 匹配企业、账套、事项编号和对象编号，不按同名显示文本或部分条件降级。
func (c Case) find(cat scopecatalog.Catalog) (target, bool) {
	if cat.TenantID != c.TenantID || cat.BookID != strconv.FormatInt(c.BookID, 10) || cat.Version == "" {
		return target{}, false
	}
	var match target
	for _, it := range cat.Items {
		if it.ID != c.ItemID {
			continue
		}
		if match.item.ID != "" || it.Resource == "" || it.Action == "" || (c.Filename != "") != (it.Action == "download") {
			return target{}, false
		}
		p, err := scopecatalog.NormalizeProfile(it.Profile)
		if err != nil || len(p.Fields) > 0 && len(c.Fields) == 0 {
			return target{}, false
		}
		match.profile, match.item = p, it
	}
	return match.object(c.ObjectID)
}

// object 对重复对象或空对象一律拒绝，不依赖目录顺序选择第一项。
func (t target) object(id string) (target, bool) {
	for _, o := range t.item.Objects {
		if o.ID != id {
			continue
		}
		if t.obj.ID != "" || o.Kind == "" || o.Key == "" {
			return target{}, false
		}
		t.obj = o
	}
	return t, t.obj.ID != ""
}

// owns 本人优先比较实际归属人。指定人员有明确归属时必须与原人员稳定键一致。
func (t target) owns(c Case, person string) bool {
	switch t.obj.Kind {
	case "SELF":
		subject := c.Subject
		if subject == "" {
			subject = c.Maker
		}
		return t.obj.Key == "SELF" && person == subject
	case "PERSON":
		return c.Subject == "" || c.Subject == t.obj.Key
	case "GROUP", "COMPANY", "DEPARTMENT", "STORE", "PAY_GROUP":
		return true
	default:
		return false
	}
}

// check 同一行必须完整通过。适用拒绝已由上游独立汇总，在检查任何允许行之前拦截。
func (t target) check(c Case, in Input, out *api.AccessDecision) *api.AccessDecision {
	req := policy.Request{Tenant: int64(c.TenantID), Book: c.BookID, Member: in.MemberID, Actor: in.Person, Maker: c.Maker, At: in.At,
		Date: c.Day, Menu: t.item.Resource, Action: t.item.Action, Flow: c.Flow, Node: c.Node, State: c.state(), Objects: []string{t.obj.ID}, Group: t.obj.Group}
	// 没有可用授权也沿用统一判定的输入与职责分离结论。
	out.Reason = policy.Decide(req, nil).Reason
	for _, row := range in.Rows {
		if !t.matches(row, c.BookID) {
			continue
		}
		grant := t.grant(req, row)
		result := c.evaluate(req, grant)
		if result.Allowed {
			out.Allowed, out.Reason, out.Origin = true, result.Reason, Origin(row)
			return out
		}
		out.Reason = result.Reason
	}
	return out
}

// matches 对照已经核实过的修订和对象，工资组及业务日不得借用其他有效行。
func (t target) matches(row scopeproof.Row, book int64) bool {
	return row.BookID == book && row.ItemID == t.item.ID && row.ObjectID == t.obj.ID && row.Kind == t.obj.Kind && row.Key == t.obj.Key &&
		row.Group == t.obj.Group && day(row.First) && day(row.Last) && Origin(row) != nil
}

// grant 范围读取已经按核验时刻验证授权起点、菜单、权限映射、来源版本和组织有效性。
func (t target) grant(req policy.Request, r scopeproof.Row) policy.Grant {
	g := policy.Grant{Tenant: req.Tenant, Book: r.BookID, Member: req.Member, From: req.At, Until: r.Until, First: r.First, Last: r.Last,
		Enabled: true, Menu: t.item.Resource, Action: t.item.Action, Node: t.profile.Node, Flow: t.profile.Flow, State: t.profile.States,
		Fields: t.profile.Fields, Ceiling: []string{t.obj.ID}, Objects: []string{r.ObjectID}}
	if r.Group != "" {
		g.Groups = []string{r.Group}
	}
	return g
}

// evaluate 同一字段要求多个用途时逐个询问同一份授权，不合并不同来源。
func (c Case) evaluate(req policy.Request, g policy.Grant) policy.Decision {
	grants := []policy.Grant{g}
	decision := policy.Decide(req, grants)
	if !decision.Allowed {
		return decision
	}
	for key, uses := range c.Fields {
		for _, use := range uses {
			req.Fields = map[string]string{key: use}
			if decision = policy.Decide(req, grants); !decision.Allowed {
				return decision
			}
		}
	}
	return decision
}
