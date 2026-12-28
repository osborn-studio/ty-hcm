// 新版受理只从原件恢复冻结的观察日、列和行清单，禁止与旧版或工资请求混用。
package directory

import (
	"context"
	"encoding/json/v2"
	"slices"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// dailyEnvelope 受控文件只允许一个独立的日名册请求。
type dailyEnvelope struct {
	Daily *dailyManifest `json:"daily"` // 生成和领取共用的原件
}

// decodeDaily 重构原行摘要和固定文件种类，绝不把浏览器提交的旧请求改作日名册。
func decodeDaily(raw []byte) (*exportEnvelope, error) {
	var doc dailyEnvelope
	if json.Unmarshal(raw, &doc, json.RejectUnknownMembers(true)) != nil || doc.Daily == nil || !doc.Daily.valid() {
		return nil, roles.ErrConflict
	}
	m := doc.Daily
	e := &exportEnvelope{Daily: m, Request: &api.PersonnelExportRequest{Kind: "EXPORT", RequestId: m.Order.ID}}
	for _, mark := range m.Rows {
		if !payrollExportDigest(mark[0]) || !payrollExportDigest(mark[1]) {
			return nil, roles.ErrConflict
		}
		e.Marks = append(e.Marks, orgDigest(mark[0], mark[1]))
	}
	return e, nil
}

// valid 原始请求必须包含名册快照并与受理时的固定日期一致。
func (m *dailyManifest) valid() bool {
	q := m.Order.Export.Query
	_, dayErr := time.Parse(time.DateOnly, m.Day)
	_, fieldErr := perfile.DailyColumns(m.Order.Export.Fields)
	return validKey(m.Order.ID) && q.Snapshot != "" && dayErr == nil && (q.Day == "" || q.Day == m.Day) && fieldErr == nil &&
		m.Owner != "" && len(m.Coverage) > 0 && !slices.Contains(m.Coverage, "")
}

// DailySource 由真实日名册装载器提供，在当前办理或后台锁内按原账号及账套查授权。
type DailySource func(context.Context, roles.Editor) ExportRecheck

// dailyCheck 每次重取当前身份的额度归属与投影，缺少来源或绑定错配一律拒绝。
func (x *rosterSession) dailyCheck(s SelfAccess) ExportRecheck {
	return func(action string, q per.DailyQuery, fields []string) (ExportProjection, error) {
		if s.DailySource == nil {
			return ExportProjection{}, roles.ErrForbidden
		}
		check := s.DailySource(x.ctx, x.Editor)
		if check == nil {
			return ExportProjection{}, roles.ErrForbidden
		}
		// 使用本次动作和列集重新查权，同时核对额度持有人。
		p, e := check(action, q, fields)
		if e != nil {
			return ExportProjection{}, e
		}
		return x.checkDailyOwner(p, action, q, fields)
	}
}

// checkDailyOwner 先核额度归属，不选手机时不加载、不保留任何资料定位。
func (x *rosterSession) checkDailyOwner(p ExportProjection, action string, q per.DailyQuery, fields []string) (ExportProjection, error) {
	if p.Quota != x.exportQuota() {
		return ExportProjection{}, roles.ErrForbidden
	}
	if slices.Contains(fields, "phone") {
		return x.phoneScope(p, action, q)
	}
	p.phones = nil
	return p, nil
}

// dailyFrozen 按原受理时点恢复冻结行，不能把重新领取时刻当成新的保留起点。
func (e *exportEnvelope) dailyFrozen(b *ent.HcmPerBatch) (*FrozenRoster, error) {
	m := e.Daily
	var cfg exportFilter
	if m == nil || b.Kind != "EXPORT" || b.CreatedAt.IsZero() || b.Digest != orgDigest(m.Order) || json.Unmarshal(b.Criteria, &cfg) != nil ||
		cfg.Version != 1 || cfg.Columns != orgDigest(e.Marks) || cfg.Scope != b.ScopeDigest || cfg.Dependencies != orgDigest(b.Digest, b.SnapshotVersion) {
		return nil, roles.ErrConflict
	}
	// 使用受理时点和原观察日，防止重取时延长有效期或跨日换行。
	f := &FrozenRoster{request: m.Order.Export.clone(), owner: m.Owner, created: b.CreatedAt, coverage: slices.Clone(m.Coverage)}
	f.request.Query.Day = m.Day
	f.request.Query.Page, f.request.Query.Snapshot = 0, ""
	if f.request.scope() != b.ScopeDigest {
		return nil, roles.ErrConflict
	}
	for _, v := range m.Rows {
		f.marks = append(f.marks, exportRowMark{identity: v[0], digest: v[1]})
	}
	return f, nil
}

// dailyContent 生成阶段重验并生成成品。领取只核当前原行与原列，不重新生成文件。
func (x *rosterSession) dailyContent(s SelfAccess, b *ent.HcmPerBatch, e *exportEnvelope, download bool) (*exportContent, error) {
	f, err := e.dailyFrozen(b)
	if err != nil {
		return nil, err
	}
	content := &exportContent{marks: e.Marks}
	s = s.forDailyFile(f)
	if slices.Contains(f.request.Fields, "phone") {
		run := phoneRun{x: x, batch: b, frozen: f}
		content.raw, err = run.content(s, download)
		return content, err
	}
	// 领取只核对旧文件的授权交集，生成才允许构建工作簿。
	if download {
		_, err = f.original(x.Now, "DOWNLOAD", x.dailyCheck(s))
		return content, err
	}
	file, err := f.Generate(x.Now, x.dailyCheck(s))
	if err != nil {
		return nil, err
	}
	return &exportContent{marks: e.Marks, raw: file.raw}, nil
}
