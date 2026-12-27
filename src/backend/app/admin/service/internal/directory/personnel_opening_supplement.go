// 在册人员只凭当前根、同证件或公司原号复用，同名异人仍不能自动补缺。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	owner "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// markerPerson 按证件标记定位唯一有效档案，未命中返回零值。
func (x *openingSession) markerPerson(marker string) (int64, string, error) {
	rows, err := x.Tx.HcmPerSecret.Query().Where(secret.TenantID(x.lookup.Tenant), secret.Item("ID"),
		secret.Marker(marker), secret.PurgedAtIsNil(), secret.EraseState("OPEN")).All(x.ctx)
	if err != nil {
		return 0, "", err
	}
	ids := map[int64]bool{}
	for _, row := range rows {
		if row.PersonID == nil {
			return 0, "", roles.ErrConflict
		}
		ids[*row.PersonID] = true
	}
	if len(ids) == 0 {
		return 0, "", nil
	}
	if len(ids) != 1 {
		return 0, "", roles.ErrConflict
	}
	id := int64(0)
	for v := range ids {
		id = v
	}
	p, err := x.openingActivePerson(id)
	if err != nil {
		return 0, "", err
	}
	return p.ID, p.PersonKey, nil
}

// ownerPerson 用本次各公司原号批量定位号主，多个现档不能混作一人。
func (x *openingSession) ownerPerson(rows []perfile.Row) (int64, string, error) {
	pairs, companies, numbers := openingPairs(rows)
	owners, err := x.Tx.HcmPerStaffOwner.Query().Where(owner.TenantID(x.lookup.Tenant),
		owner.CompanyKeyIn(companies...), owner.StaffNoIn(numbers...)).All(x.ctx)
	if err != nil {
		return 0, "", err
	}
	subjects := map[string]bool{}
	for _, row := range owners {
		if pairs[row.CompanyKey+"\x1f"+row.StaffNo] {
			subjects[row.SubjectKey] = true
		}
	}
	if len(subjects) == 0 {
		return 0, "", nil
	}
	if len(subjects) != 1 {
		return 0, "", roles.ErrConflict
	}
	root := ""
	for v := range subjects {
		root = v
	}
	p, err := x.openingOwnerPerson(root)
	if err != nil {
		return 0, "", err
	}
	return p.ID, p.PersonKey, nil
}

// openingPairs 收集本次各行的公司与公司原号配对及查询集合。
func openingPairs(rows []perfile.Row) (map[string]bool, []string, []string) {
	pairs, companies, numbers := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, row := range rows {
		company, number := row.Values["公司"], row.Values["原工号"]
		if company == "" || number == "" {
			continue
		}
		pairs[company+"\x1f"+number] = true
		companies[company], numbers[number] = true, true
	}
	return pairs, keysOf(companies), keysOf(numbers)
}

// keysOf 稳定列出去重后的非空文本键。
func keysOf(rows map[string]bool) []string {
	out := make([]string, 0, len(rows))
	for v := range rows {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// openingPerson 只接受企业内有效且未合并的现档。
func (x *openingSession) openingActivePerson(id int64) (*ent.HcmPerPerson, error) {
	p, err := x.Tx.HcmPerPerson.Query().Where(person.TenantID(x.lookup.Tenant), person.ID(id),
		person.State("ACTIVE"), person.CanonicalIDIsNil()).Only(x.ctx)
	if err != nil || p.PersonKey == "" {
		return nil, roles.ErrConflict
	}
	return p, nil
}

// openingOwnerPerson 公司原号只归当前有效根，已合并别名不得直接承接。
func (x *openingSession) openingOwnerPerson(root string) (*ent.HcmPerPerson, error) {
	p, err := x.Tx.HcmPerPerson.Query().Where(person.TenantID(x.lookup.Tenant), person.PersonKey(root),
		person.State("ACTIVE"), person.CanonicalIDIsNil()).Only(x.ctx)
	if err != nil || p.PersonKey == "" {
		return nil, roles.ErrConflict
	}
	return p, nil
}

// sameNameOther 存在其他同名有效档案时不能自动补缺或新建。
func (x *openingSession) sameNameOther(id int64, name string) error {
	q := x.Tx.HcmPerPerson.Query().Where(person.TenantID(x.lookup.Tenant), person.DisplayName(name),
		person.State("ACTIVE"), person.CanonicalIDIsNil())
	if id > 0 {
		q = q.Where(person.IDNEQ(id))
	}
	exists, err := q.Exist(x.ctx)
	if err != nil || exists {
		return roles.ErrConflict
	}
	return nil
}

// openingCaseKey 同人不同补缺内容各自成单，同内容重传仍命中同一原单。
func (x *openingSession) openingCaseKey() string {
	return orgDigest([]any{"OPENING_CASE", x.unit.Key, x.unit.Digest})
}

// openingCompanies 按当前名单行列出涉及的公司键，保持出现顺序。
func (x *openingSession) openingCompanies() []string {
	seen, out := map[string]bool{}, make([]string, 0, len(x.parts))
	for _, part := range x.parts {
		if part.post == nil || part.post.EmployerKey == "" || seen[part.post.EmployerKey] {
			continue
		}
		seen[part.post.EmployerKey] = true
		out = append(out, part.post.EmployerKey)
	}
	return out
}
