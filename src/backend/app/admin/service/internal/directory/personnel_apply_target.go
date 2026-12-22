// 批量核对既有入职原单，更新只允许写当前经办人原版本。
package directory

import (
	"encoding/json"
	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	// 以受限的原业务字段定位目标。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperitem"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// originalIndex 多个原单同时命中时，不自动决定更新哪一份。
type originalIndex map[string]*ent.HcmRevision

// originals 只加载本批主行关联的原单，覆盖不同办理账套以防重复新建。
func (x *importSession) originals(groups []perfile.Group) (originalIndex, error) {
	keys := make([]any, 0, len(groups))
	for _, g := range groups {
		r := groupOrigin(g)
		if r.Tab == "人员" {
			keys = append(keys, r.Values["来源键"])
		}
	}
	// 只有人员主行需要查询既有入职原单。
	if len(keys) == 0 {
		return originalIndex{}, nil
	}
	rows, err := x.Tx.HcmRevision.Query().Where(hcmrevision.TenantID(x.access.q.Tenant), hcmrevision.FormKey("entry"),
		hcmrevision.ApprovalStateNotIn("VOID", "RETURNED", "WITHDRAWN"), func(s *sql.Selector) {
			s.Where(sqljson.ValueIn(s.C(hcmrevision.FieldPayload), keys, sqljson.Path("Key")))
		}).All(x.ctx)
	if err != nil {
		return nil, err
	}
	return indexOriginals(rows)
}

// indexOriginals 只解析服务器既有的固定表单。
func indexOriginals(rows []*ent.HcmRevision) (originalIndex, error) {
	out := originalIndex{}
	for _, r := range rows {
		var v struct{ Key string }
		if json.Unmarshal(r.Payload, &v) != nil {
			return nil, roles.ErrConflict
		}
		if _, seen := out[v.Key]; seen {
			// 同一来源关联多单必须拒绝自动匹配。
			out[v.Key] = nil
		} else {
			out[v.Key] = r
		}
	}
	return out, nil
}

// reference 受控文件版本与当时的原业务版本一起冻结。
func (j *importRun) reference(key string) string {
	r, found := j.original[key]
	ref := j.file.Version
	if !found {
		return ref
	}
	if r == nil {
		return ref + ".ambiguous"
	}
	return ref + "." + orgDigest(r.BookID, r.CaseID, r.ID, r.Version, r.RevisionNo, r.ApprovalState)
}

// target 检查实际原件版本，旧预检不能采用后来新增或编辑的草稿。
func (a *applyRun) target(e *entrySession, g *ent.HcmPerGroup) (*ent.HcmRevision, error) {
	index, err := (&importSession{workSession: e.workSession, access: e.access}).originals([]perfile.Group{a.byKey[g.GroupKey]})
	if err != nil {
		return nil, err
	}
	a.original = index
	key := e.input.SourceKey
	stale, err := e.Tx.HcmPerItem.Query().Where(hcmperitem.GroupID(g.ID), hcmperitem.DataRefNEQ(a.reference(key))).Exist(e.ctx)
	// 原业务版本与私有文件版本一起比对。
	if err != nil {
		return nil, err
	}
	row, found := index[key]
	if stale || found && row == nil || found != (a.mode == "UPDATE") {
		return nil, roles.ErrConflict
	}
	return row, nil
}

// writeTarget 更新掩码仅限本次明确提供的字段，原值由既有保存流程合并。
func (a *applyRun) writeTarget(e *entrySession, g *ent.HcmPerGroup) (applicationRef, error) {
	target, err := a.target(e, g)
	if err != nil {
		return applicationRef{}, err
	}
	e.input.RequestId = a.in.CommandId
	if target == nil {
		return importedDraft(e.writeEntry("CREATE"))
	}
	// 空更新不能充当一次成功办理。
	if e.input.UpdateMask == "" {
		return applicationRef{}, roles.ErrInvalid
	}
	e.input.RevisionId = fmt.Sprint(target.ID)
	e.input.RevisionNo = fmt.Sprint(target.RevisionNo)
	e.input.ExpectedVersion = fmt.Sprint(target.Version)
	return importedDraft(e.writeEntry("SAVE"))
}

// importedDraft 只在完整原单已保存后返回引用。
func importedDraft(d *api.PersonnelDraftReply, err error) (applicationRef, error) {
	if err != nil {
		return applicationRef{}, err
	}
	return draftRef(d)
}
