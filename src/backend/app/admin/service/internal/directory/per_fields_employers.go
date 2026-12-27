// 保留已核准的雇主键与门店对应，复用名册的编制及已批准范围。
package directory

import (
	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	"fmt"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmpercapacity"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"slices"
)

// fieldUnit 仅投影批准范围，不读取来源文件和员工资料。
type fieldUnit struct {
	Book    string `json:"book"`    // 来源的业务账套
	Company string `json:"company"` // 实际雇主
	Store   string `json:"store"`   // 业务门店编号
}

// includeEmployers 同一店可在多家雇主范围内，但不将同账套其他门店一并纳入。
func (s *fieldSession) includeEmployers(units map[string][]uint32) (map[string][]uint32, error) {
	orgs, keys := employerStores(units)
	if len(orgs) == 0 {
		return units, nil
	}
	rows, err := s.Tx.HcmPerCapacity.Query().Where(c.TenantID(int64(s.Actor.TenantID)), c.OrgIDIn(orgs...)).Unique(true).Select(c.FieldCompanyKey, c.FieldOrgID).All(s.ctx)
	if err != nil {
		return nil, err
	}
	// 实际编制和已审批范围都能确定此店所属的雇主。
	for _, r := range rows {
		units[r.CompanyKey] = append(units[r.CompanyKey], uint32(r.OrgID))
	}
	if err = s.approvedStores(units, keys); err != nil {
		return nil, err
	}
	for key, ids := range units {
		slices.Sort(ids)
		units[key] = slices.Compact(ids)
	}
	s.orgProof = orgDigest(s.orgProof, units)
	return units, nil
}

// approvedStores 按业务账套和已审批来源投影实际雇主，门店必须仍是当日主核算范围。
func (s *fieldSession) approvedStores(units map[string][]uint32, keys map[string]uint32) error {
	var rows []fieldUnit
	err := s.Tx.HcmPerPolicy.Query().Where(p.TenantID(int64(s.Actor.TenantID)), p.Kind("APPROVAL"), p.StateIn("LEGACY", "CONFIRMED")).Modify(func(q *sql.Selector) {
		col := q.C(p.FieldSpec)
		q.Where(sqljson.ValueIsNotNull(col, sqljson.Path("bookId")))
		q.Where(sqljson.ValueIsNotNull(col, sqljson.Path("store")))
		q.Where(sqljson.ValueIsNotNull(col, sqljson.Path("company")))
		// 主账按每个实际门店核对，不能拿登录账套替代。
		q.Select().AppendSelectExprAs(sqljson.ValuePath(col, sqljson.Path("bookId"), sqljson.Unquote(true)), "book")
		q.AppendSelectExprAs(sqljson.ValuePath(col, sqljson.Path("store"), sqljson.Unquote(true)), "store")
		q.AppendSelectExprAs(sqljson.ValuePath(col, sqljson.Path("company"), sqljson.Unquote(true)), "company").Distinct()
	}).Scan(s.ctx, &rows)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if id := keys[r.Store]; id != 0 && r.Book == fmt.Sprint(s.primary[id]) && matchKey(r.Company) {
			units[r.Company] = append(units[r.Company], id)
		}
	}
	return nil
}

// employerStores 用相同的已授权门店集合查询编制及审批依据。
func employerStores(units map[string][]uint32) ([]int64, map[string]uint32) {
	var orgs []int64
	keys := map[string]uint32{}
	for _, ids := range units {
		for _, id := range ids {
			orgs = append(orgs, int64(id))
			keys[fmt.Sprint(id)] = id
		}
	}
	return orgs, keys
}
