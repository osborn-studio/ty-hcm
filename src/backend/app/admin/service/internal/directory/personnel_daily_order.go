// 新名册文件沿用同一批次、实名额度和受理回执。生成和下载按原工作集合核对。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DailyOrder 只收名册原请求与请求号，额度和单位范围不接受外部指定。
type DailyOrder struct {
	ID     string      // 同账号原请求号
	Export DailyExport // 当前观察日、条件和选列
}

// scope 规范为实际筛选和列集，同一范围的翻页、排序、重新取快照都不产生新额度。
func (r DailyExport) scope() string {
	q := r.Query
	q.Page, q.Size, q.Snapshot, q.OrderBy, q.Descending = 0, 0, "", "", false
	if q.Tab == "" {
		q.Tab = "ACTIVE"
	}
	fields := slices.Clone(r.Fields)
	slices.Sort(fields)
	return orgDigest("PER_EXPORT_SCOPE", "EXPORT", q, slices.Compact(fields))
}

// CreateDaily 仅供装配完整的日名册入口调用，受理提交后才按原批启动生成。
func (s SelfAccess) CreateDaily(ctx context.Context, q DailyOrder) (*api.PersonnelExportReply, error) {
	if s.Store == nil || s.Files == nil || s.Files.db == nil || s.DailySource == nil {
		return nil, roles.ErrForbidden
	}
	q.Export = q.Export.clone()
	out, e := rosterWork(ctx, s, true, func(x *rosterSession) (*api.PersonnelExportReply, error) {
		return x.receiveDaily(s, q, x.dailyCheck(s))
	})
	if e == nil {
		s.scheduleExport(q.ID, out)
	}
	return out, e
}

// receiveDaily 本人重验后先查原受理，同一请求号不能更换筛选或选列。
func (x *rosterSession) receiveDaily(s SelfAccess, q DailyOrder, check ExportRecheck) (*api.PersonnelExportReply, error) {
	binding, e := x.exportIdentity(s)
	if e != nil {
		return nil, e
	}
	grant, e := q.Export.grant("CREATE", check)
	if e != nil {
		return nil, e
	}
	if grant.Quota != x.exportQuota() || grant.Basis.Principal == "" {
		return nil, roles.ErrForbidden
	}
	return x.acceptDaily(q, binding, grant)
}

// acceptDaily 查原命令时不扣额，同号更改选列或范围一律拒绝。
func (x *rosterSession) acceptDaily(q DailyOrder, binding int64, grant ExportProjection) (*api.PersonnelExportReply, error) {
	cmd, e := x.findExport(q.ID, binding)
	if e != nil {
		return nil, e
	}
	if cmd == nil {
		return x.newDaily(q, binding, grant)
	}
	if cmd.RequestDigest != orgDigest(q) {
		return nil, roles.ErrConflict
	}
	return x.exportCommandProgress(cmd, binding)
}

// newDaily 冻结本次已查的授权，不在锁内重复查版。原请求号没有回执才能进入。
func (x *rosterSession) newDaily(q DailyOrder, binding int64, grant ExportProjection) (*api.PersonnelExportReply, error) {
	f, e := q.Export.Freeze(x.Now, func(string, per.DailyQuery, []string) (ExportProjection, error) { return grant, nil })
	if e != nil {
		return nil, e
	}
	a := &exportAcceptance{binding: binding, scope: f.request.scope(), request: &api.PersonnelExportRequest{RequestId: q.ID, Kind: "EXPORT"}}
	if e = x.checkExportCapacity("EXPORT", a.scope); e != nil {
		return nil, e
	}
	return x.persistDaily(q, a, f)
}

// dailyManifest 受控材料中只留原请求、授权依据和逐行摘要，不含任何导出值。
type dailyManifest struct {
	Order    DailyOrder  // 原请求意图，必须能核对受理时的命令摘要
	Day      string      // 受理时已确定的实际观察日
	Owner    string      // 授权身份摘要
	Coverage []string    // 授权范围标记
	Rows     [][2]string // 工作标记及获准列内容摘要
}

// stageDaily 复用既有私有存储。受理原件不复用旧协议的字段白名单。
func (a *exportAcceptance) stageDaily(q DailyOrder, f *FrozenRoster) error {
	m := dailyManifest{Order: q, Day: f.request.Query.Day, Owner: f.owner, Coverage: f.coverage}
	for _, v := range f.marks {
		m.Rows = append(m.Rows, [2]string{v.identity, v.digest})
		a.marks = append(a.marks, orgDigest(v.identity, v.digest))
	}
	raw, e := json.Marshal(dailyEnvelope{Daily: &m})
	if e != nil {
		return e
	}
	a.manifest, e = perstore.StageImport("json", raw)
	return e
}

// persistDaily 锁内登记命令、原批、清单和审计。事务未提交时调用方按原材料规则清理。
func (x *rosterSession) persistDaily(q DailyOrder, a *exportAcceptance, f *FrozenRoster) (*api.PersonnelExportReply, error) {
	if e := a.stageDaily(q, f); e != nil {
		return nil, e
	}
	req := x.request("PER_EXPORT", q.ID, x.exportObject(a.binding), q)
	req.ActionCode = "PER_EXPORT"
	// 原件暂存后才登记受理命令，写入失败清理未提交对象。
	cmd, e := x.record(req, "EXPORT", "ACCEPTED")
	if e != nil {
		a.discard()
		return nil, e
	}
	b, e := x.saveExportBatch(a, cmd)
	if e == nil {
		e = x.recordDaily(a, cmd, b, q.Export.Query.Tab)
	}
	if e != nil {
		a.discard()
		return nil, e
	}
	return exportReply(cmd, b, nil)
}

// recordDaily 额度取受理提交的原批，签发阶段不能再次扣减。
func (x *rosterSession) recordDaily(a *exportAcceptance, cmd *ent.HcmCommand, b *ent.HcmPerBatch, tab string) error {
	if e := x.linkAcceptanceManifest(a, cmd, b); e != nil {
		return e
	}
	if tab == "" {
		tab = "ACTIVE"
	}
	_, e := x.log(cmd, fmt.Sprint(b.ID), workLog{After: b.Version, Receipt: b.Digest, Tab: tab})
	return e
}
