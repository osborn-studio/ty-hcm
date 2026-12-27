// 查阅前按本次可办理的账套和已核门店批量加载资料版，授权与员工人数无关。
package directory

import (
	"fmt"
	"slices"

	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	policyrow "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpercapacity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// fieldPolicies 一份原授权可以适用多个公司，但各公司的版本、字段和期间必须分开。
func (x *rosterSession) fieldPolicies() error {
	companies, err := x.fieldCompanies()
	if err != nil {
		return err
	}
	if len(companies) == 0 {
		return roles.ErrForbidden
	}
	// 授权范围为空时不能触发无界查询。
	versions, err := perstore.LoadFieldVersions(x.ctx, x.Tx.Client(), x.access.q.Tenant, companies)
	if err != nil {
		return err
	}
	var list []rosterPermit
	for _, p := range x.permits {
		list = append(list, x.forCompanies(p, companies, versions)...)
	}
	// 筛选权限只受平台目录与已配置版本影响，不能因本页空结果而跳过核权。
	x.permits, err = validatePermits(list, x.query)
	return err
}

// fieldCompanies 从已授权的业务账套、门店的实际主核算及公司编制中取查版范围，不从筛选输入或人员结果猜公司。
func (x *rosterSession) fieldCompanies() ([]string, error) {
	stores := fieldStores(x.permits)
	if len(stores) == 0 {
		return nil, nil
	}
	tenant := x.access.q.Tenant
	companies, err := x.Tx.HcmPerCapacity.Query().Where(hcmpercapacity.TenantID(tenant), hcmpercapacity.OrgIDIn(stores...)).
		Unique(true).Select(hcmpercapacity.FieldCompanyKey).Strings(x.ctx)
	if err != nil {
		return nil, err
	}
	// 未占编制、旧任职与待入职仍需按原账套的公司核对，不使用审批人员授予查看权。
	books := x.fieldBooks(stores)
	keys, err := x.Tx.HcmFlowRule.Query().Where(hcmflowrule.TenantID(tenant), hcmflowrule.BusinessCode("PER"), hcmflowrule.BookIDIn(books...)).
		Unique(true).Select(hcmflowrule.FieldCompanyKey).Strings(x.ctx)
	if err != nil {
		return nil, err
	}
	return x.withOriginCompanies(stores, append(companies, keys...))
}

// withOriginCompanies 旧账套正式发布审批规则前也能查询空名册。只索引已批准范围内公司键，不能读取或复用旧来源办理新业务。
func (x *rosterSession) withOriginCompanies(stores []int64, companies []string) ([]string, error) {
	keys := make([]any, len(stores))
	for i, id := range stores {
		keys[i] = fmt.Sprint(id)
	}
	// 未送稿、隐藏行、个人身份和来源原文均不参与功能授权。
	rows, err := x.Tx.HcmPerPolicy.Query().Where(policyrow.TenantID(x.access.q.Tenant), policyrow.Kind("APPROVAL"),
		policyrow.StateIn("LEGACY", "CONFIRMED")).Modify(func(s *sql.Selector) {
		col := s.C(policyrow.FieldSpec)
		s.Where(sqljson.ValueEQ(col, fmt.Sprint(x.Actor.BookID), sqljson.Path("bookId")))
		s.Where(sqljson.ValueIn(col, keys, sqljson.Path("store")))
		s.Where(sqljson.ValueIsNotNull(col, sqljson.Path("company")))
		s.SelectExpr(sqljson.ValuePath(col, sqljson.Path("company"), sqljson.Unquote(true))).Distinct()
	}).Strings(x.ctx)
	if err != nil {
		return nil, err
	}
	// 不因有多条原件或规则重复展开同一家公司。
	companies = append(companies, rows...)
	slices.Sort(companies)
	return slices.Compact(companies), nil
}

// fieldStores 只展开查阅资格，不从备注写入资格扩大读取范围。
func fieldStores(permits []rosterPermit) []int64 {
	var stores []int64
	for _, p := range permits {
		if id, err := per.RecordID(p.Row.Key); err == nil && rosterReader(p.Action) {
			stores = append(stores, id)
		}
	}
	slices.Sort(stores)
	return slices.Compact(stores)
}

// fieldBooks 汇总查看另核授权门店的主核算账套，不能借此扩张实际核算期间。
func (x *rosterSession) fieldBooks(stores []int64) []int64 {
	books := []int64{x.Actor.BookID}
	for _, l := range x.links {
		if l.Mapping.Purpose == "PRIMARY" && slices.Contains(stores, int64(l.Org)) {
			books = append(books, l.Mapping.BookID)
		}
	}
	slices.Sort(books)
	return slices.Compact(books)
}

// forCompanies 按目录叶子确定真实门店编号，禁止用前端传来的公司或门店直接选版。
func (x *rosterSession) forCompanies(p rosterPermit, companies []string, versions perstore.FieldVersions) []rosterPermit {
	id, err := per.RecordID(p.Row.Key)
	if err != nil {
		return nil
	}
	var list []rosterPermit
	for _, key := range companies {
		v, ok := versions.Resolve(key, id)
		if !ok {
			continue
		}
		// 逐份核基础查看及备注，不以另一家公司的一份授权替代。
		limited := p.limitFields(key, v)
		if limited.allowed(x.access.q) {
			list = append(list, limited)
		}
	}
	return list
}

// limitFields 旧名册列只能收窄，保留原掩码和独立备注资格，不提升为经办。两级版号均进入快照和行键。
func (p rosterPermit) limitFields(company string, v perstore.FieldVersion) rosterPermit {
	original := p.Fields
	p.Company, p.Base, p.Edition, p.matrix = company, v.Company, v.Store, v.Matrix
	p.Fields = make(map[string][]string, len(original))
	for key, uses := range original {
		if p.matrixField(key) {
			p.Fields[key] = uses
		}
	}
	// 历史工资需同一份现薪授权。缺项只剔除该列，不连带隐藏其他已获权的名册列。
	if p.Action == "storeView" && p.mode("salary") != "read" {
		delete(p.Fields, "history.salary")
	}
	return p
}

// matrixField 旧名册授权中的标识、原单和计量字段保留各自专门用途，不能用它们申请资料原文。
func (p rosterPermit) matrixField(key string) bool {
	if p.Action != "roster" {
		return p.matrix.Allows(p.Action, key, p.Action == "note")
	}
	switch key {
	case "card":
		key = "bank.number"
	case "period":
		key = "date"
	case "kind":
		key = "status"
	// 其余独立用途只沿用平台明确准予的字段。
	case "personNo", "employmentNo", "segmentNo", "origin", "orgVersion", "share", "fte", "currency", "bookId", "payor":
		return true
	case "worksite", "orgId":
		key = "store"
	}
	return p.matrix.Allows("handle", key, false)
}
