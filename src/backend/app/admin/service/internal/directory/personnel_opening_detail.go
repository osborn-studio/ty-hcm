// 核对明细按人分页，不向浏览器交付工作簿或资料库定位。
package directory

import (
	"context"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

// OpeningDetail 每次重新选账核权和检查原件状态。
func (s SelfAccess) OpeningDetail(ctx context.Context, in *api.OpeningPageRequest, vault data.SecretRepo) (out *api.OpeningDetailReply, err error) {
	err = s.openingRead(ctx, in, true, func(p *openingPage) error {
		var e error
		p.vault = vault
		rows := openingWindow(p.people, in)
		if in.Returned {
			out, e = p.returns(rows)
		} else {
			out, e = p.details(rows)
		}
		return e
	})
	return out, err
}

// details 先批量检查受控原件，再按当前矩阵投影。
func (p *openingPage) details(rows []*openingItem) (*api.OpeningDetailReply, error) {
	out := &api.OpeningDetailReply{Total: uint32(len(p.people)), Version: p.version}
	reads, err := p.sources(rows)
	if err != nil {
		return nil, err
	}
	return p.render(out, rows, reads)
}

// sources 每份原件都按受理之初的命令核对。
func (p *openingPage) sources(rows []*openingItem) ([]*data.OpeningRead, error) {
	var reads []*data.OpeningRead
	for _, v := range rows {
		p.rev, p.frozen = v.rev, v.f
		u := p.openingUse(*v.lines[0].CommandID, v.doc.CompanyKey)
		reads = append(reads, &data.OpeningRead{Use: u, Ref: v.f.Ref})
	}
	if err := p.vault.OpeningPages(p.ctx, p.Tx, reads); err != nil {
		return nil, err
	}
	return reads, nil
}

// render 所有行都须匹配原件的真实公司和工号。
func (p *openingPage) render(out *api.OpeningDetailReply, rows []*openingItem, reads []*data.OpeningRead) (*api.OpeningDetailReply, error) {
	for i, v := range rows {
		person, err := p.person(v, reads[i].Rows)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, person)
	}
	if err := p.labels(out.Items); err != nil {
		return nil, err
	}
	return out, p.logViews(rows, "OPENING_DETAIL")
}

// person 工号、门店和行号一一匹配，禁止使用别组或部分原件。
func (p *openingPage) person(v *openingItem, rows []perfile.Row) (*api.OpeningPerson, error) {
	if len(rows) != len(v.lines) {
		return nil, roles.ErrConflict
	}
	item := &api.OpeningPerson{GroupId: fmt.Sprint(v.lines[0].GroupID), Snapshot: v.f.Facts, SameName: proto.Bool(v.same || v.f.Duplicate)}

	for i, r := range rows {
		// 回验原行的门店、公司和原号。
		line, values := v.lines[i], r.Values
		if len(r.Issues) != 0 || r.Line != int(line.RowNo) || line.CompanyKey != values["公司"] || values["门店"] != fmt.Sprint(v.storeAt(i)) {
			return nil, roles.ErrConflict
		}
		if line.StaffNo == nil || *line.StaffNo != values["原工号"] {
			return nil, roles.ErrConflict
		}
		// 复用计数前读取的同一个资料版。
		version, ok := p.fields.Resolve(line.CompanyKey, v.storeAt(i))
		if !ok {
			return nil, roles.ErrForbidden
		}
		item.Rows = append(item.Rows, openingColumns(values, version.Matrix))
	}
	return item, nil
}

// openingColumns 核对人按经办列只读，工资和电话不在该页投影。
func openingColumns(values map[string]string, m per.FieldMatrix) *api.OpeningCompanyRow {
	fields := map[string]string{}
	columns := map[string]string{"name": "姓名", "staffNo": "原工号", "identity.number": "证件号码", "company": "公司", "store": "门店", "position": "岗位",
		"bank.name": "开户银行", "bank.number": "银行卡号", "relation": "用工类型", "date": "入职日期", "status": "员工状态", "balance": "是否占用编制", "exemptReason": "不占用的原因"}
	// 无权项连字段名一起省略。
	for key, col := range columns {
		if m.Allows("handle", key, false) {
			fields[key] = values[col]
		}
	}
	return &api.OpeningCompanyRow{Fields: fields}
}

// labels 只给已授权的店岗和公司补名称。
func (p *openingPage) labels(people []*api.OpeningPerson) error {
	var rows []*api.OpeningCompanyRow
	batch := data.NameBatch{Tenant: p.Actor.TenantID, Book: p.Actor.BookID, Day: p.lookup.Day}
	for _, v := range people {
		for _, r := range v.Rows {
			rows = append(rows, r)
			batch.Rows = append(batch.Rows, pageKeys(r.Fields))
		}
	}
	// 空页不补名称。
	if len(rows) == 0 {
		return nil
	}
	names, err := data.LoadPersonnelNames(p.ctx, p.Tx.Client(), batch)
	if err != nil {
		return err
	}
	openingLabels(rows, names)
	return nil
}

// openingLabels 用工类型已为核准模板中文原文。
func openingLabels(rows []*api.OpeningCompanyRow, names []data.NameKeys) {
	for i, row := range rows {
		for key, name := range pageLabels(row.Fields, names[i]) {
			if key != "relation" {
				row.Fields[key+"Name"] = name
			}
		}
	}
}

// returns 原件用途已终止，仅回读修订决定与原受理行，不能借用核对权限解封。
func (p *openingPage) returns(rows []*openingItem) (*api.OpeningDetailReply, error) {
	out := &api.OpeningDetailReply{Total: uint32(len(p.people)), Version: p.version}
	for _, v := range rows {
		item := &api.OpeningPerson{GroupId: fmt.Sprint(v.lines[0].GroupID), ReturnReason: v.rev.DecisionReason}
		// 原号和公司已通过当前资料矩阵核实。
		for i, line := range v.lines {
			version, ok := p.fields.Resolve(line.CompanyKey, v.storeAt(i))
			if !ok || line.StaffNo == nil {
				return nil, roles.ErrConflict
			}
			fields := map[string]string{"staffNo": *line.StaffNo}
			if version.Matrix.Allows("handle", "company", false) {
				fields["company"] = line.CompanyKey
			}
			item.Rows = append(item.Rows, &api.OpeningCompanyRow{Fields: fields})
		}
		// 只回传定位信息和修改意见。
		out.Items = append(out.Items, item)
	}
	return out, p.logViews(rows, "OPENING_RETURN")
}
