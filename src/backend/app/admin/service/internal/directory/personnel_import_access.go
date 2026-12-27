// 新版导入在原业务事务中对每行核实同一授权及当前公司、门店资料版。
package directory

import (
	"context"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
)

// ImportPermit 由服务端按核准岗位和工资组定位，主体均取锁内归并后的自然人。
type ImportPermit struct {
	Request policy.Request // 本行业务账套、授权对象、经办和有效日
	Org     int64          // 上述授权对象实际对应的门店
	Grants  []policy.Grant // 同一目录视图中的完整分配及适用拒绝
}

// ImportAuthority 仅在本次预检或确认事务中有效，不能由客户端传入。
type ImportAuthority struct {
	Layout perfile.ImportLayout // 核准的模板版本
	Rows   map[int]ImportPermit // 由岗位和原号核定的逐行授权范围
}

// Restrict 只会收紧原件、身份及岗位的核验结果，缺版或缺行时不能选中。
func (x ImportIndex) Restrict(ctx context.Context, db *ent.Client, a ImportAuthority) (ImportIndex, error) {
	x, _, err := x.restrictRows(ctx, db, a)
	return x, err
}

// restrictRows 授权和资料版只查一次，拒绝时保留对应的模板位置。
func (x ImportIndex) restrictRows(ctx context.Context, db *ent.Client, a ImportAuthority) (ImportIndex, map[int]int, error) {
	cols := map[int]int{}
	x.Reviews = maps.Clone(x.Reviews)
	companies := x.restrictCompanies(a, cols)
	if len(companies) == 0 {
		return x, cols, nil
	}
	// 只为经过整行核权的公司批量读取资料矩阵。
	versions, err := perstore.LoadFieldVersions(ctx, db, x.Tenant, slices.Collect(maps.Keys(companies)))
	if err != nil {
		return ImportIndex{}, nil, err
	}
	x.limitImportFields(a, versions, cols)
	return x, cols, nil
}

// restrictCompanies 绑定本行的操作资格后，才汇总本次需要重核资料版的公司。
func (x ImportIndex) restrictCompanies(a ImportAuthority, cols map[int]int) map[string]struct{} {
	companies := map[string]struct{}{}
	// 先用平台核准范围裁剪查版集合，未核身份不参与查询。
	for line, r := range x.Reviews {
		f := x.Facts[line]
		if r.Checked && !a.Rows[line].permits(x.Tenant, f, a.Layout) {
			cols[line] = a.Rows[line].scopeColumn(a.Layout, f)
			r.Checked = false
		}
		x.Reviews[line] = r
		if r.Checked {
			companies[f.Company] = struct{}{}
		}
	}
	return companies
}

// permits 文件写和实际资料须由同一份导入授权覆盖，不能借用另一行的授权。
func (p ImportPermit) permits(tenant int64, f perfile.ImportIdentity, l perfile.ImportLayout) bool {
	q := p.Request
	if p.Org <= 0 || q.Tenant != tenant || q.Book != f.Book || q.Group == "" || f.Subject == "" || f.Company == "" || q.Actor == f.Subject {
		return false
	}
	q.Action = "import"
	if !per.Allows(q, p.Grants) {
		return false
	}
	// 单项拒绝不能被文件资格覆盖，未知模板一律封闭。
	q.Menu, q.State, q.Flow, q.Node = "personnel", "STATELESS", "", ""
	q.Fields = importLeaves(l)
	return len(q.Fields) > 0 && p.readWrite(q)
}

// readWrite 一份授权须覆盖同一资料的核对和写入，拒绝任一用途即阻断。
func (p ImportPermit) readWrite(q policy.Request) bool {
	read := q
	read.Fields = maps.Clone(q.Fields)
	for k := range read.Fields {
		if k != "file" {
			read.Fields[k] = "read"
		}
	}
	allowed := false
	// 每份授权独立覆盖读写，不将不同来源的许可拼接。
	for _, g := range p.Grants {
		one := []policy.Grant{g}
		view, write := policy.Decide(read, one), policy.Decide(q, one)
		if view.Reason == policy.ReasonExplicitDeny || write.Reason == policy.ReasonExplicitDeny {
			return false
		}
		allowed = allowed || view.Allowed && write.Allowed
	}
	return allowed
}

// importLeaves 原工号和状态核准后沿用，不因导入授予改号能力。
func importLeaves(l perfile.ImportLayout) map[string]string {
	fields := map[string]string{"file": "write", "name": "write", "company": "write", "store": "write", "position": "write",
		"relation": "write", "payGroup": "write", "salary": "write", "date": "write", "exemptReason": "write"}
	switch l {
	case perfile.HireLayout:
		return fields
	case perfile.OpeningLayout:
		fields["staffNo"], fields["status"] = "read", "read"
		for _, k := range []string{"department", "phone", "identity.kind", "identity.number", "bank.name", "bank.number"} {
			fields[k] = "write"
		}
		return fields
	}
	return nil
}

// limitImportFields 只保留经办列允许的资料，独立门店不与公司权限拼接。
func (x ImportIndex) limitImportFields(a ImportAuthority, versions perstore.FieldVersions, cols map[int]int) {
	fields := importLeaves(a.Layout)
	delete(fields, "file")
	for line, r := range x.Reviews {
		if !r.Checked {
			continue
		}
		v, ok := versions.Resolve(x.Facts[line].Company, a.Rows[line].Org)
		// 核权仍遍历完整资料集合。多项失败时只报模板中最靠前的已知位置。
		r.Checked = ok
		for k, use := range fields {
			if ok && v.Matrix.Allows("handle", k, use == "write") {
				continue
			}
			r.Checked = false
			if c := slices.Index(importColumns(a.Layout), k) + 1; c > 0 && (cols[line] == 0 || c < cols[line]) {
				cols[line] = c
			}
		}
		x.Reviews[line] = r
	}
}
