// 名册导出先对本次各工作分别核资料矩阵、当前身份和文件动作，受理阶段不读取任何手机原文。
package directory

import (
	"fmt"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ErrDailyPhoneMissing 仅在全部行已核权后报告未登记，不能由解封失败推断。
var ErrDailyPhoneMissing = fmt.Errorf("未登记手机: %w", roles.ErrConflict)

// ErrDailyPhoneScope 未授权、混合范围及资料不再可用共享同一提示。
var ErrDailyPhoneScope = fmt.Errorf("请减少列或缩小范围: %w", roles.ErrForbidden)

// dailyPhone 由 0025 的现值来源按同工作装入，仅有明确的未登记结果能标记 absent。
type dailyPhone struct {
	row    data.ExportPhoneRow // 受理工作的资料位置，不含原文
	access DailyAssignment     // 当前目录中该行的全部授权及拒绝
	absent bool                // 已核实未登记
}

// dailyPhones 原人原账的单次批量读取，不能作为导出结果缓存。
type dailyPhones struct {
	store  data.SecretRepo       // 本企业钥匙和逐工作计期复核
	source map[string]dailyPhone // 逐行实际归属与资料版本
	phase  string                // 本次经办、生成或下载
}

// phoneScope 在本次办理事务内一次核完所有可能命中的工作。缺资料入口时拒绝整列。
func (x *rosterSession) phoneScope(p ExportProjection, phase string, query per.DailyQuery) (ExportProjection, error) {
	s := p.phones
	if s == nil || len(s.source) == 0 || s.store.Keys == nil || s.store.Uses.Clock == nil || s.store.Uses.Scopes == nil {
		return ExportProjection{}, ErrDailyPhoneScope
	}
	if !slices.Contains([]string{"CREATE", "GENERATE", "DOWNLOAD", "PREVIEW"}, phase) {
		return ExportProjection{}, ErrDailyPhoneScope
	}
	// 读取的是原查询这次用到的公司和门店两级资料版。
	versions, err := perstore.LoadFieldVersions(x.ctx, x.Tx.Client(), int64(x.Actor.TenantID), s.companies())
	if err != nil {
		return ExportProjection{}, err
	}
	// 只有当前仍有完整授权的工作才能参与后续原行交集，缩小范围时不主动读取其他号码。
	day := query.Day
	if day == "" {
		day = p.Basis.Today
	}
	p.phones = x.phoneGrants(*s, phase, day, versions)
	p.phones.restrictOwners(p.Basis)
	return p, nil
}

// phoneOwner 从 0061 已核实的实际段校验 0025 的资料归属，不能用同公司其他人的可用手机替代。
type phoneOwner struct {
	person  int64  // 当前保留人
	job     int64  // 未经替代的实际工作
	org     int64  // 该工作实际门店
	company string // 核准公司
}

// matches 即便两人都获准导出，也只能按当时各自的工作取号。
func (o phoneOwner) matches(line dailyPhone) bool {
	r := line.row
	return o.person > 0 && o.person == r.Person && o.job == r.Work && o.company == r.Company && o.org == line.access.Org
}

// restrictOwners 不给授权行中被调换的现值签发读取位置。
func (p *dailyPhones) restrictOwners(b RosterBasis) {
	for k, line := range p.source {
		if !b.phoneOwners[k].matches(line) {
			delete(p.source, k)
		}
	}
}

// companies 只读每个原公司一份当期版本。
func (s *dailyPhones) companies() []string {
	companies := map[string]bool{}
	for _, a := range s.source {
		companies[a.access.Company] = true
	}
	return slices.Collect(maps.Keys(companies))
}

// phoneGrants 先按原工作锁内授予核身份、门店、组和期间，领取另核独立下载资格。
func (x *rosterSession) phoneGrants(src dailyPhones, phase, day string, v perstore.FieldVersions) *dailyPhones {
	out := &dailyPhones{store: src.store, phase: phase, source: map[string]dailyPhone{}}
	for k, r := range src.source {
		a, q := r.access, r.access.Request
		if q.Tenant != int64(x.Actor.TenantID) || q.Book != x.Actor.BookID || q.Member != int64(x.Actor.MembershipID) || q.Actor != x.access.q.Actor || q.Date != day {
			continue
		}
		if k != dailyIdentity(a.Work) || a.Company != r.row.Company || !a.stage() {
			continue
		}
		m, ok := v.Resolve(a.Company, a.Org)
		if !ok {
			continue
		}
		// 背景任务使用原账号本次取锁时刻，不使用受理时的资格。
		a.Request.At = x.Now
		if a.allowsPhone(m.Matrix, phase == "DOWNLOAD") {
			out.source[k] = r
		}
	}
	return out
}

// allowsPhone 同时验证原文字段与独立的名册导出权，普通查看或复制不能代替。
func (a DailyAssignment) allowsPhone(matrix per.FieldMatrix, download bool) bool {
	q := a.Request
	if q.Action != "storeView" && q.Action != "handle" {
		return false
	}
	q.Fields = map[string]string{"name": "read", "phone": "read"}
	if a.Work.Kind != "ENTRY" {
		q.Fields["staffNo"] = "read"
	}
	access := per.FieldAccess{Subject: a.Work.Root}
	if !access.AllowsVersion(q, a.Grants, matrix) {
		return false
	}
	// 生成和下载分别交给 0012 的原子动作目录判定。
	q.Action = "export"
	if !per.Allows(q, a.Grants) {
		return false
	}
	q.Action = "export_download"
	return !download || per.Allows(q, a.Grants)
}

// mark 只冻结资料版和密文定位的摘要，换工作、换版或换密文都不能沿用原批。
func (s *dailyPhones) mark(id string, fields []string, values map[string]string) (exportRowMark, map[string]string, error) {
	a, ok := s.source[id]
	if !ok {
		return exportRowMark{}, nil, ErrDailyPhoneScope
	}
	delete(values, "phone")
	selected := make([]string, len(fields))
	for i, k := range fields {
		if k == "phone" {
			continue
		}
		if selected[i], ok = values[k]; !ok {
			return exportRowMark{}, nil, roles.ErrForbidden
		}
	}
	// 缺号和缺权分开处理，明文和低熵手机号的摘要均不写清单。
	digest, err := a.frozenRef()
	if err != nil {
		return exportRowMark{}, nil, err
	}
	return exportRowMark{identity: id, digest: orgDigest(id, fields, selected, digest)}, values, nil
}

// frozenRef 单独纳入不参与公开序列化的密文版本。
func (a dailyPhone) frozenRef() (string, error) {
	r := a.row
	if r.Person < 1 || r.Work < 1 || r.Company == "" {
		return "", ErrDailyPhoneScope
	}
	if a.unregistered() {
		return "", ErrDailyPhoneMissing
	}
	if a.absent || r.Ref.Item != "PHONE" || r.Ref.Tenant != a.access.Request.Tenant || r.Ref.ID < 1 || r.Ref.UID == "" || r.Ref.Version < 1 {
		return "", ErrDailyPhoneScope
	}
	if r.Profile < 1 || r.Edition < 1 || r.Version < 1 {
		return "", ErrDailyPhoneScope
	}
	return orgDigest(r, r.Ref.Version), nil
}

// unregistered 只有已获权且来源明确声明未登记时才能提示缺号。
func (a dailyPhone) unregistered() bool {
	r := a.row
	return a.absent && r.Profile == 0 && r.Ref == (data.SecretRef{}) && r.Version == 0 && r.Edition == 0
}
