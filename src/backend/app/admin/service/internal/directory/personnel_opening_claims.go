// 已采用的原来源只读，只有真正新增的公司原号才登记本次在办。
package directory

import (
	claim "go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	effect "go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	use "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
)

// adoptedOrigins 批量查本企业已采用的 OPENING 来源键。
func (x *openingSession) adoptedOrigins() (map[string]bool, error) {
	out := map[string]bool{}
	origins := x.partOrigins()
	if len(origins) == 0 {
		return out, nil
	}
	rows, err := x.Tx.HcmPerEffect.Query().Where(effect.TenantID(x.lookup.Tenant), effect.SourceSystem("PER"),
		effect.SourceKind("OPENING"), effect.SourceKeyIn(origins...), effect.SourceVersion("1")).Select(effect.FieldSourceKey).Strings(x.ctx)
	if err != nil {
		return nil, err
	}
	for _, v := range rows {
		out[v] = true
	}
	return out, nil
}

// activeOwnerCompanies 只列当前仍有效的在职公司，离职旧来源不得补缺。
func (x *openingSession) activeOwnerCompanies() (map[string]bool, error) {
	out := map[string]bool{}
	companies := x.openingCompanies()
	if x.frozen.Person <= 0 || len(companies) == 0 {
		return out, nil
	}
	// 按本批名单的账套业务日核实根和已合并别名的工号用途，不按数据库时刻截日。
	ids, err := x.openingPersonAliases()
	if err != nil {
		return nil, err
	}
	rows, err := x.Tx.HcmPerStaffUse.Query().Where(use.TenantID(x.lookup.Tenant), use.PersonIDIn(ids...),
		use.Role("WORK"), use.ReplacedByIsNil(), use.CompanyKeyIn(companies...), use.ValidFromLTE(x.lookup.Day),
		use.Or(use.ValidUntilIsNil(), use.ValidUntilGT(x.lookup.Day))).Select(use.FieldCompanyKey).Strings(x.ctx)
	if err != nil {
		return nil, err
	}
	for _, v := range rows {
		out[v] = true
	}
	return out, nil
}

// openingPersonAliases 列出当前根及已合并别名，供在职范围一次批量查询。
func (x *openingSession) openingPersonAliases() ([]int64, error) {
	aliases, err := x.Tx.HcmPerPerson.Query().Where(person.TenantID(x.lookup.Tenant), person.State("MERGED"),
		person.CanonicalID(x.frozen.Person)).IDs(x.ctx)
	if err != nil {
		return nil, err
	}
	return append([]int64{x.frozen.Person}, aliases...), nil
}

// revisionClaims 只返回本修订实际登记并仍 OPEN 的启用来源。
func (x *openingSession) revisionClaims() (map[string]bool, error) {
	out := map[string]bool{}
	origins := x.partOrigins()
	if len(origins) == 0 {
		return out, nil
	}
	// 只回读本修订仍占用的在办来源，旧行没有新来源。
	rows, err := x.Tx.HcmPerClaim.Query().Where(claim.TenantID(x.lookup.Tenant), claim.RevisionID(x.rev.ID),
		claim.SourceSystem("PER"), claim.SourceKind("OPENING"), claim.SourceKeyIn(origins...), claim.SourceVersion("1"),
		claim.State("OPEN")).Select(claim.FieldSourceKey).Strings(x.ctx)
	if err != nil {
		return nil, err
	}
	for _, v := range rows {
		out[v] = true
	}
	return out, nil
}

// partOrigins 按名单顺序收集各公司来源键，禁止重复占同一来源。
func (x *openingSession) partOrigins() []string {
	out := make([]string, 0, len(x.parts))
	for _, y := range x.parts {
		if y.origin != "" {
			out = append(out, y.origin)
		}
	}
	return out
}
