// 导出列表复用本人命令和签发凭据，三次批量读取不打开任何文件。
package directory

import (
	"encoding/json"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperartifact"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exportHistory 只列最近一天未到期的本人名册，不混入工资文件。
func (x *rosterSession) exportHistory(self SelfAccess) (*api.PersonnelExportReply, error) {
	binding, err := x.exportIdentity(self)
	if err != nil {
		return nil, err
	}
	q := x.access.q
	rows, err := x.Tx.HcmPerBatch.Query().Where(b.TenantID(q.Tenant), b.BookID(q.Book), b.Kind("EXPORT"), b.OwnerID(int64(x.Actor.UserID)), b.BindingID(binding),
		b.ExpiresAtGT(x.Now), b.CreatedAtGT(x.Now.Add(-24*time.Hour))).Order(ent.Desc(b.FieldCreatedAt, b.FieldID)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	page := &api.PersonnelExportReply{TimeZone: q.At.Location().String()}
	if len(rows) == 0 {
		return page, nil
	}
	return page, x.historyExports(rows, binding, page)
}

// exportIndex 严格绑定受理命令和当前文件，清单只提供人数。
type exportIndex struct {
	commands map[int64]*ent.HcmCommand     // 本人受理号
	files    map[int64]*ent.HcmPerArtifact // 已签发原文件
	counts   map[int64]uint32              // 受理时行数
}

// historyExports 先按本人绑定与成员筛命令，再按原批摘要核对。
func (x *rosterSession) historyExports(rows []*ent.HcmPerBatch, binding int64, page *api.PersonnelExportReply) error {
	var ids, batches []int64
	for _, v := range rows {
		ids = append(ids, v.CommandID)
		batches = append(batches, v.ID)
	}
	q := x.access.q
	commands, err := x.Tx.HcmCommand.Query().Where(c.IDIn(ids...), c.TenantID(q.Tenant), c.BookID(q.Book), c.ActorKey(accessPrincipal(x.Actor)), c.ActionCode("PER_EXPORT"), c.ObjectKey(x.exportObject(binding))).All(x.ctx)
	if err != nil {
		return err
	}
	index := exportIndex{map[int64]*ent.HcmCommand{}, map[int64]*ent.HcmPerArtifact{}, map[int64]uint32{}}
	for _, v := range commands {
		index.commands[v.ID] = v
	}
	if err = x.historyArtifacts(batches, index); err != nil {
		return err
	}
	return index.appendRows(page, rows)
}

// historyArtifacts 不以受理清单版本代替下载版本。
func (x *rosterSession) historyArtifacts(ids []int64, index exportIndex) error {
	q := x.access.q
	files, err := x.Tx.HcmPerArtifact.Query().Where(a.TenantID(q.Tenant), a.BookID(q.Book), a.BatchIDIn(ids...), a.KindIn("MANIFEST", "ROSTER"), a.StateIn(exportArtifactStates("EXPORT")...)).All(x.ctx)
	if err != nil {
		return err
	}
	for _, v := range files {
		var m exportManifest
		if json.Unmarshal(v.Manifest, &m) != nil || m.Version != 1 {
			return roles.ErrConflict
		}
		index.counts[v.BatchID] = m.Count
		if v.Kind == "ROSTER" {
			if index.files[v.BatchID] != nil {
				return roles.ErrConflict
			}
			index.files[v.BatchID] = v
		}
	}
	return nil
}

// appendRows 只有已完成的批次才携带原签发版本与摘要。
func (index exportIndex) appendRows(out *api.PersonnelExportReply, rows []*ent.HcmPerBatch) error {
	for _, b := range rows {
		cmd := index.commands[b.CommandID]
		if cmd == nil || cmd.RequestDigest != b.Digest {
			continue
		}
		var file *ent.HcmPerArtifact
		if b.State == "COMPLETED" {
			file = index.files[b.ID]
		}
		v, err := exportReply(cmd, b, file)
		if err != nil {
			return err
		}
		row := &api.PersonnelExportRecord{RequestId: v.RequestId, BatchId: v.BatchId, State: v.State, Issue: v.Issue, CreatedAt: b.CreatedAt.UTC().Format(time.RFC3339Nano),
			GeneratedAt: v.GeneratedAt, ExpiresAt: v.ExpiresAt, Rows: index.counts[b.ID], Version: v.Version, Digest: v.Digest}
		out.Items = append(out.Items, row)
	}
	return nil
}
