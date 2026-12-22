package directory

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmfileref"
	"time"
)

// Events 按当前可审计的单据和请求号回查。
func (w Workflow) Events(ctx context.Context, q *api.WorkQuery) (*api.WorkEvents, error) {
	out := &api.WorkEvents{}
	err := w.run(ctx, false, false, func(x *workSession) error {
		t, all, err := x.find(q.CaseId, q.Revision)
		if err != nil {
			return err
		}
		if !t.canAudit() {
			return ErrForbidden
		}
		visible := map[int32]bool{}
		for _, v := range all {
			visible[v.Value.Number] = v.canAudit() && (q.Revision == 0 || q.Revision == v.Value.Number)
		}
		return t.events(out, q.RequestKey, visible)
	})
	return out, err
}

// events 批量关联命令，只查本原单事件。
func (t *ticket) events(out *api.WorkEvents, key string, visible map[int32]bool) error {
	tenant, b := int64(t.Actor.TenantID), t.Actor.BookID
	rows, err := t.Tx.HcmEvent.Query().Where(hcmevent.TenantID(tenant), hcmevent.BookID(b), hcmevent.ObjectKey(caseRef(t.row.CaseID))).
		Order(ent.Desc(hcmevent.FieldID)).All(t.ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	ids := make([]int64, 0, len(rows))
	for _, e := range rows {
		ids = append(ids, valueOf(e.CommandID))
	}
	cmds, err := t.Tx.HcmCommand.Query().Where(hcmcommand.TenantID(tenant), hcmcommand.BookID(b), hcmcommand.IDIn(ids...)).All(t.ctx)
	if err != nil {
		return err
	}
	return collectEvents(out, rows, cmds, workFilter{key: key, visible: visible})
}

// workTrace 不复制申请原文、退回说明或文件内容。
func workTrace(e *ent.HcmEvent, key string) *api.WorkTrace {
	var l workLog
	if json.Unmarshal(e.Details, &l) != nil {
		return nil
	}
	return &api.WorkTrace{Id: e.ID, Action: e.EventCode, At: e.CreatedAt.UTC().Format(time.RFC3339Nano), Revision: l.Revision,
		Actor: e.ActorKey, Outcome: e.Outcome, RequestKey: key, ReasonCode: valueOf(e.ReasonCode), TraceId: e.TraceID,
		PreviousVersion: valueOf(e.PreviousVersion), Version: valueOf(e.NewVersion)}
}

// File 不生成长期公开地址。每次下载都重新核对权限与原件内容。
func (w Workflow) File(ctx context.Context, q *api.WorkQuery) (*api.WorkFile, error) {
	var out *api.WorkFile
	err := w.run(ctx, false, true, func(x *workSession) error {
		t, _, err := x.find(q.CaseId, q.Revision)
		if err != nil {
			return err
		}
		v, ok := t.material()
		if !t.visible() || !ok || !t.allow(x.me, "download") {
			return ErrForbidden
		}
		if err = t.fileRef(v); err != nil {
			return err
		}
		out, err = t.download(q, v)
		return err
	})
	return out, err
}

// fileRef 下载必须命中原修订提交时保存的归属。
func (t *ticket) fileRef(v workFile) error {
	n, err := t.Tx.HcmFileRef.Query().Where(hcmfileref.TenantID(int64(t.Actor.TenantID)), hcmfileref.BookID(t.Actor.BookID),
		hcmfileref.RevisionID(t.row.ID), hcmfileref.FileID(int64(v.ID)), hcmfileref.FileVersion(v.Version),
		hcmfileref.ContentDigest(t.Evidence), hcmfileref.RemovedAtIsNil()).Count(t.ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrForbidden
	}
	return nil
}

// collectEvents 依据授权范围和请求号筛选轨迹。
func collectEvents(out *api.WorkEvents, rows []*ent.HcmEvent, cmds []*ent.HcmCommand, filter workFilter) error {
	key, visible := filter.key, filter.visible
	keys := map[int64]string{}
	for _, c := range cmds {
		keys[c.ID] = c.RequestKey
	}
	for _, e := range rows {
		k := keys[valueOf(e.CommandID)]
		if key != "" && k != key {
			continue
		}
		if v := workTrace(e, k); v != nil && visible[v.Revision] {
			out.Items = append(out.Items, v)
		}
	}
	return nil
}

// workFilter 只筛选已获权的事件。
type workFilter struct {
	key     string         // 目标请求号
	visible map[int32]bool // 允许访问的修订
}

// download 先落审计再发放正文。
func (t *ticket) download(q *api.WorkQuery, v workFile) (*api.WorkFile, error) {
	x := t.workSession
	ref := caseRef(t.row.CaseID)
	c, err := x.record(x.request("FILE", rand.Text(), ref, q), ref, "COMPLETED")
	if err != nil {
		return nil, err
	}
	id, err := x.log(c, ref, workLog{Revision: t.Value.Number, ReasonDigest: t.Evidence})
	if err != nil {
		return nil, err
	}
	out := &api.WorkFile{Filename: fmt.Sprintf("org-%d-%d.txt", t.row.CaseID, t.Value.Number), Content: []byte(v.Text), AuditId: fmt.Sprint(id)}
	return out, nil
}
