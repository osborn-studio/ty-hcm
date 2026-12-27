// 手机列在受理时只绑定真实工作、资料版本和密文定位，明文交给已有签发仓储按用途另取。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"maps"
	"slices"
)

// contactSources 手机导出每次重核实际工作、生成和下载动作。
func (r *dailyRead) contactSources() (*dailyPhones, error) {
	owners := r.basis.phoneOwners
	people := map[int64]bool{}
	for _, o := range owners {
		people[o.person] = true
	}
	refs, err := r.phoneReferences(slices.Collect(maps.Keys(people)))
	if err != nil {
		return nil, err
	}
	grants := append(r.filePermits("export"), r.filePermits("export_download")...)
	phones := &dailyPhones{store: r.vault, source: map[string]dailyPhone{}}
	// 同人多工作仍须分别持有对应资料用途。
	for k, o := range owners {
		a := r.rows[k]
		row, ok := refs[o.person]
		row.Person, row.Work, row.Company = o.person, o.job, o.company
		phones.source[k] = dailyPhone{row: row, access: a.withFileGrants(grants), absent: !ok}
	}
	return phones, nil
}

// withFileGrants 文件资格必须来自同一授权对象及实际工资组。
func (a DailyAssignment) withFileGrants(grants []filePermit) DailyAssignment {
	a.Grants = slices.Clone(a.Grants)
	for _, p := range grants {
		if p.matches(a.Work.Fields["store"], a.Request.Group) && slices.Contains(a.Request.Objects, p.row.ObjectID) {
			a.Grants = append(a.Grants, p.grant(a.Request))
		}
	}
	return a
}

// phoneReferences 一次查询全部现行手机资料，不取任何明文或密文正文。
func (r *dailyRead) phoneReferences(people []int64) (map[int64]data.ExportPhoneRow, error) {
	if len(people) == 0 {
		return nil, ErrDailyPhoneScope
	}
	ps, err := r.Tx.HcmPerProfile.Query().Where(p.TenantID(r.access.q.Tenant), p.PersonIDIn(people...), p.FieldCode("PHONE"), p.ActiveUntilIsNil(), p.ActiveFromLTE(r.Now)).All(r.ctx)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, v := range ps {
		if v.SecretID == nil {
			return nil, ErrDailyPhoneScope
		}
		ids = append(ids, *v.SecretID)
	}
	// 仅取得可用定位，实际用途及内容由 ExportPhones 复核。
	ss, err := r.Tx.HcmPerSecret.Query().Where(s.TenantID(r.access.q.Tenant), s.IDIn(ids...), s.Item("PHONE"), s.PurgedAtIsNil(), s.EraseState("OPEN")).Select(s.FieldID, s.FieldPersonID, s.FieldTenantID, s.FieldUID, s.FieldVersion, s.FieldItem).All(r.ctx)
	if err != nil {
		return nil, err
	}
	return phoneIndex(ps, ss)
}

// phoneIndex 同一保留人不能同时存在两个现行版。
func phoneIndex(ps []*ent.HcmPerProfile, ss []*ent.HcmPerSecret) (map[int64]data.ExportPhoneRow, error) {
	byID := map[int64]*ent.HcmPerSecret{}
	for _, row := range ss {
		byID[row.ID] = row
	}
	out := map[int64]data.ExportPhoneRow{}
	for _, v := range ps {
		row := byID[*v.SecretID]
		if row == nil || row.PersonID == nil || *row.PersonID != v.PersonID || out[v.PersonID].Profile != 0 {
			return nil, ErrDailyPhoneScope
		}
		ref := data.SecretRef{ID: row.ID, UID: row.UID, Version: row.Version, Item: row.Item, Tenant: row.TenantID}
		out[v.PersonID] = data.ExportPhoneRow{Profile: v.ID, Edition: v.Edition, Version: v.Version, Ref: ref}
	}
	return out, nil
}
