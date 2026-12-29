// 导出内容方：创建时给出完整工作簿和全量稳定行摘要，领取时按当前授权与依赖只重算行摘要；受理、落库、切片和比对由受理方负责。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// exportContent 一次导出的内容方结果，三类内容均只在当前事务内有效。
type exportContent struct {
	raw     []byte        // 创建时生成的完整工作簿，领取时为空
	marks   []string      // 全量获权行的稳定摘要：普通名册每行一个，工资名册每片一个
	payroll *payrollBatch // 工资名册已完成排序的整组上下文，普通名册或领取时为空
}

// exportContentFor 按导出类型分派：创建重验查看和生成资格后生成文件，领取在原生成资格外另核独立下载资格并只重算行摘要。
func (x *rosterSession) exportContentFor(s SelfAccess, q *api.PersonnelExportRequest, download bool) (*exportContent, error) {
	switch q.GetKind() {
	case "EXPORT":
		return x.rosterExportContent(s, q, download)
	case "PAYROLL":
		return x.payrollExportContent(s, q, download)
	}
	// 未知类型或缺少类型都是坏请求。
	return nil, roles.ErrInvalid
}

// exportScope 文件动作须完整覆盖的导出范围。
type exportScope struct {
	stores map[string]string // 门店业务键 → 须覆盖的工资组，空值表示不限工资组
	span   orgfacts.Period   // 须覆盖的整个观察期
}

// filePermit 一份可参与文件动作判定的独立授权来源，不与查看授权或其他来源拼接。
type filePermit struct {
	item    scopecatalog.Item    // 目录事项
	row     scopeproof.Row       // 已核原始来源
	profile scopecatalog.Profile // 归一化后的受控资料
}

// exportQualified 创建和领取都重验原生成资格；领取时另须同范围的独立下载资格，两者缺一即拒绝。
func (x *rosterSession) exportQualified(issue, receive string, scope exportScope, download bool) error {
	// 原生成资格在创建和领取时都必须仍然有效。
	if err := x.fileAllowed(issue, scope); err != nil {
		return err
	}
	// 领取另需同范围的独立下载资格，创建时不要求。
	if download {
		return x.fileAllowed(receive, scope)
	}
	return nil
}

// fileAllowed 导出范围内的每个门店都须由单份文件动作授权完整覆盖，缺一即整体拒绝，不拼接多份授权。
func (x *rosterSession) fileAllowed(action string, scope exportScope) error {
	// 没有获权门店时无从形成文件资格。
	if len(scope.stores) == 0 {
		return roles.ErrForbidden
	}
	covered := x.coveredStores(scope, x.filePermits(action))
	// 任一门店未被完整覆盖即拒绝。
	for store := range scope.stores {
		if !covered[store] {
			return roles.ErrForbidden
		}
	}
	return nil
}

// coveredStores 名册列提示和导出受理按相同门店、工资组与期间判定。
func (x *rosterSession) coveredStores(scope exportScope, permits []filePermit) map[string]bool {
	covered := map[string]bool{}
	for _, p := range permits {
		x.coverScope(p, scope, covered)
	}
	return covered
}

// coverScope 一份授权先按观察期整段核对，再只登记与其对象和工资组同时匹配的门店。
func (x *rosterSession) coverScope(p filePermit, scope exportScope, covered map[string]bool) {
	// 观察期任一端未被这一份授权覆盖时，不提供任何门店的资格。
	if !x.allowed(p, scope.span) {
		return
	}
	// 循环只在内存中逐店匹配，不含查询。
	for store, group := range scope.stores {
		// 对象与工资组限定须同时命中。
		if p.matches(store, group) {
			covered[store] = true
		}
	}
}

// filePermits 只取同一文件动作的门店授权行；目录资料非法或适用显式拒绝的来源不提供资格。
func (x *rosterSession) filePermits(action string) []filePermit {
	r := x.access
	items := personnelItems(r.cat)
	var list []filePermit
	// 循环只在内存中筛选已加载的独立授权行，不含查询。
	for _, row := range r.proof.Rows {
		it, known := items[row.ItemID]
		// 其他动作、非门店对象和适用显式拒绝的来源不属于文件资格。
		if !known || it.Action != action || row.Kind != "STORE" || r.proof.Denied(r.cat, it.ID, row.ObjectID) {
			continue
		}
		// 目录资料非法的行不提供任何资格。
		if profile, err := scopecatalog.NormalizeProfile(it.Profile); err == nil {
			list = append(list, filePermit{item: it, row: row, profile: profile})
		}
	}
	return list
}

// allowed 单份授权须以同一对象、当前账户和时点覆盖观察期首末两个业务日；两端都由这一份放行才视为完整覆盖。
func (x *rosterSession) allowed(p filePermit, span orgfacts.Period) bool {
	q := x.access.q
	// 每次只核对一个目录对象，禁止借用其他对象或其他授权的条件。
	q.Action, q.Group, q.Objects = p.item.Action, p.row.Group, []string{p.row.ObjectID}
	// 观察期没有有限末日时无从核对业务日覆盖。
	last, err := per.InclusiveLast(span)
	if err != nil {
		return false
	}
	// 同一份授权分别按首日和末日判定，时点与账户取自当前登录。
	g := []policy.Grant{p.grant(q)}
	q.Date = span.From
	first := per.Allows(q, g)
	q.Date = last
	return first && per.Allows(q, g)
}

// grant 与名册授权同一口径构造：时点取当前时刻到来源失效时刻，业务日取来源首末日，字段、状态和流程取目录资料。
func (p filePermit) grant(q policy.Request) policy.Grant {
	row := p.row
	g := policy.Grant{Tenant: q.Tenant, Book: row.BookID, Member: q.Member, From: q.At, Until: row.Until,
		First: row.First, Last: row.Last, Enabled: true, Menu: p.item.Resource, Action: p.item.Action, Flow: p.profile.Flow,
		Node: p.profile.Node, State: p.profile.States, Fields: p.profile.Fields, Ceiling: q.Objects, Objects: q.Objects}
	// 附带工资组限定的授权只对该工资组生效。
	if row.Group != "" {
		g.Groups = []string{row.Group}
	}
	return g
}

// matches 与名册授权一致：同一门店，且不把工资组授权扩大至全店。
func (p filePermit) matches(store, group string) bool {
	return p.row.Key == store && (p.row.Group == "" || p.row.Group == group)
}
