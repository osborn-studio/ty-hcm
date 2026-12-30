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

// openingMatch 是同一行已核证件与公司原号指向的现档候选。
type openingMatch struct {
	marker string // 证件企业匹配标记
	mid    int64  // 证件归属人员
	mroot  string // 证件归属根键
	oid    int64  // 原号归属人员
	oroot  string // 原号归属根键
}

// assignOpeningPerson 同证件与原号不得指向不同现档，否则按在册或新人处理。
func (x *openingSession) assignOpeningPerson(m openingMatch) error {
	id, root, err := matchOpeningPerson(m)
	if err != nil {
		return err
	}
	// 在册人员只复用现档，其他同名候选转人工同名核对。
	if id > 0 {
		x.frozen.Person, x.frozen.Subject = id, root
		return nil
	}
	// 新人主体用企业内核准的独立匹配键派生。
	x.frozen.Subject = orgDigest([]any{"OPENING", x.lookup.Tenant, m.marker})
	return nil
}

// matchOpeningPerson 合并证件与原号归属，两者冲突即拒绝。
func matchOpeningPerson(m openingMatch) (int64, string, error) {
	if m.mid > 0 && m.oid > 0 && (m.mid != m.oid || m.mroot != m.oroot) {
		return 0, "", roles.ErrConflict
	}
	if m.mid > 0 {
		return m.mid, m.mroot, nil
	}
	return m.oid, m.oroot, nil
}

// markerPerson 按证件标记定位唯一有效档案，未命中返回零值。
func (x *openingSession) markerPerson(marker string) (int64, string, error) {
	markers, err := x.openingMarkers(marker)
	if err != nil {
		return 0, "", err
	}
	rows, err := x.markerSecrets(markers)
	if err != nil {
		return 0, "", err
	}
	id, err := markerOwnerID(rows)
	if err != nil || id == 0 {
		return 0, "", err
	}
	// 命中证件还必须落在当前有效且未合并的现档。
	p, err := x.openingActivePerson(id)
	if err != nil {
		return 0, "", err
	}
	return p.ID, p.PersonKey, nil
}

// markerSecrets 取当前有效证件密文行，清除或历史件不参与在册识别。
func (x *openingSession) markerSecrets(markers []string) ([]*ent.HcmPerSecret, error) {
	return x.Tx.HcmPerSecret.Query().Where(secret.TenantID(x.lookup.Tenant), secret.Item("ID"),
		secret.MarkerIn(markers...), secret.PurgedAtIsNil(), secret.EraseState("OPEN")).All(x.ctx)
}

// markerOwnerID 证件标记只能唯一指向一个有归属的人员。
func markerOwnerID(rows []*ent.HcmPerSecret) (int64, error) {
	ids := map[int64]bool{}
	for _, row := range rows {
		// 缺人员归属或同标记多人时不能直接复用。
		if row.PersonID == nil {
			return 0, roles.ErrConflict
		}
		ids[*row.PersonID] = true
	}
	if len(ids) > 1 {
		return 0, roles.ErrConflict
	}
	for id := range ids {
		return id, nil
	}
	return 0, nil
}

// ownerPerson 用本次各公司原号批量定位号主，多个现档不能混作一人。
func (x *openingSession) ownerPerson(rows []perfile.Row) (int64, string, error) {
	pairs, companies, numbers := openingPairs(rows)
	owners, err := x.openingOwnerRows(companies, numbers)
	if err != nil {
		return 0, "", err
	}
	root, err := openingOwnerRoot(owners, pairs)
	if err != nil || root == "" {
		return 0, "", err
	}
	// 原号主必须对应当前有效现档，已合并别名不直接承接。
	p, err := x.openingOwnerPerson(root)
	if err != nil {
		return 0, "", err
	}
	return p.ID, p.PersonKey, nil
}

// openingOwnerRows 一次批量取回本次涉及公司的号主记录。
func (x *openingSession) openingOwnerRows(companies, numbers []string) ([]*ent.HcmPerStaffOwner, error) {
	return x.Tx.HcmPerStaffOwner.Query().Where(owner.TenantID(x.lookup.Tenant),
		owner.CompanyKeyIn(companies...), owner.StaffNoIn(numbers...)).All(x.ctx)
}

// openingOwnerRoot 只采纳本次公司与原号成对命中的号主，多个根即拒绝。
func openingOwnerRoot(owners []*ent.HcmPerStaffOwner, pairs map[string]bool) (string, error) {
	subjects := map[string]bool{}
	for _, row := range owners {
		// 只有成对命中的公司原号才属于本次名单。
		if pairs[row.CompanyKey+"\x1f"+row.StaffNo] {
			subjects[row.SubjectKey] = true
		}
	}
	if len(subjects) > 1 {
		return "", roles.ErrConflict
	}
	for root := range subjects {
		return root, nil
	}
	return "", nil
}

// openingPairs 收集本次各行的公司与公司原号配对及查询集合。
func openingPairs(rows []perfile.Row) (map[string]bool, []string, []string) {
	pairs, companies, numbers := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, row := range rows {
		// 空白公司或原号不参与号主查询。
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

// openingActivePerson 接受有效根或已合并别名，统一归到当前有效根。
func (x *openingSession) openingActivePerson(id int64) (*ent.HcmPerPerson, error) {
	p, err := x.Tx.HcmPerPerson.Query().Where(person.TenantID(x.lookup.Tenant), person.ID(id)).Only(x.ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	return x.openingCanonicalPerson(p)
}

// openingOwnerPerson 公司原号归当前有效根，历史别名号主按归并链解析。
func (x *openingSession) openingOwnerPerson(root string) (*ent.HcmPerPerson, error) {
	p, err := x.Tx.HcmPerPerson.Query().Where(person.TenantID(x.lookup.Tenant), person.PersonKey(root)).Only(x.ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	return x.openingCanonicalPerson(p)
}

// openingCanonicalPerson 已合并别名仅沿当前根解析，非有效根一律拒绝。
func (x *openingSession) openingCanonicalPerson(p *ent.HcmPerPerson) (*ent.HcmPerPerson, error) {
	if p == nil || p.PersonKey == "" {
		return nil, roles.ErrConflict
	}
	if p.CanonicalID == nil {
		// 未合并档案必须仍是有效根。
		if p.State != "ACTIVE" {
			return nil, roles.ErrConflict
		}
		return p, nil
	}
	// 已合并档案只能指向当前有效根，不允许静默取历史别名。
	if p.State != "MERGED" {
		return nil, roles.ErrConflict
	}
	root, err := x.Tx.HcmPerPerson.Query().Where(person.TenantID(x.lookup.Tenant), person.ID(*p.CanonicalID),
		person.State("ACTIVE"), person.CanonicalIDIsNil()).Only(x.ctx)
	if err != nil || root.PersonKey == "" {
		return nil, roles.ErrConflict
	}
	return root, nil
}

// openingCaseKey 同人不同补缺内容各自成单，同内容重传仍命中同一原单。
func (x *openingSession) openingCaseKey() string {
	return orgDigest([]any{"OPENING_CASE", x.unit.Key, x.unit.Digest})
}

// openingCompanies 按当前名单行列出涉及的公司键，保持出现顺序。
func (x *openingSession) openingCompanies() []string {
	seen, out := map[string]bool{}, make([]string, 0, len(x.parts))
	for _, part := range x.parts {
		// 同一公司只纳入一次，跳过尚未核准岗位的行。
		if part.post == nil || part.post.EmployerKey == "" || seen[part.post.EmployerKey] {
			continue
		}
		seen[part.post.EmployerKey] = true
		out = append(out, part.post.EmployerKey)
	}
	return out
}

// openingMarkers 国内居民证件在启用模板和入职原件中的类别不同，只对该类别补查。
func (x *openingSession) openingMarkers(marker string) ([]string, error) {
	markers := []string{marker}
	if openingDocument(x.row.Values["证件类型"]) == "ID" {
		alias, err := x.vault.Keys.DocumentMarker("CN_ID", []byte(x.row.Values["证件号码"]))
		if err != nil {
			return nil, err
		}
		markers = append(markers, alias)
	}

	return markers, nil
}
