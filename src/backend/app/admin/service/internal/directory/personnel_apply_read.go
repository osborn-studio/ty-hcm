// 按发起人、企业、门店及原有绑定读取独立组，不接受任意批次编号。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperitem"
	"go-wind-admin/app/admin/service/internal/perselect"
	"go-wind-admin/app/admin/service/internal/roles"
)

// applyBatch 受控回查原命令并限定实际处置范围。
func (x *importSession) applyBatch(q *api.PersonnelImportBatchRequest) (*ent.HcmPerBatch, error) {
	cmd, err := x.findImport(q.GetRequestId())
	if err != nil {
		return nil, err
	}
	b, err := x.batch(cmd)
	if err != nil {
		return nil, err
	}
	var cfg importFilter
	// 同一账号换受托范围也不得继承选择。
	if json.Unmarshal(b.Criteria, &cfg) != nil || cfg.Authorization != x.objectKey() {
		return nil, roles.ErrForbidden
	}
	if fmt.Sprint(b.ID) != q.BatchId || b.Digest != q.Digest || !x.Now.Before(b.ExpiresAt) {
		return nil, roles.ErrConflict
	}
	return availableBatch(b)
}

// availableBatch 未完成预检的文件不会产生可操作的选择。
func availableBatch(b *ent.HcmPerBatch) (*ent.HcmPerBatch, error) {
	if b.State != "WAITING" && b.State != "PROCESSING" && b.State != "COMPLETED" {
		return nil, roles.ErrConflict
	}
	return b, nil
}

// groupList 可见性由已核对的批次确定，组序固定供选择引用使用。
type groupList []*ent.HcmPerGroup

// groups 读取本批全部组的最小提交单位。
func (x *importSession) groups(b *ent.HcmPerBatch) (groupList, error) {
	return x.Tx.HcmPerGroup.Query().Where(hcmpergroup.TenantID(b.TenantID), hcmpergroup.BookID(b.BookID),
		hcmpergroup.BatchID(b.ID)).Order(ent.Asc(hcmpergroup.FieldGroupKey)).All(x.ctx)
}

// choices 选择逻辑不接收浏览器给出的状态。
func (gs groupList) choices() []perselect.Choice {
	out := make([]perselect.Choice, len(gs))
	for i, v := range gs {
		out[i] = perselect.Choice{Key: v.GroupKey, State: v.State}
	}
	return out
}

// ImportGroups 受理仅给原单号，禁止回显身份材料。
func (s SelfAccess) ImportGroups(ctx context.Context, q *api.PersonnelImportBatchRequest) (*api.PersonnelImportGroupsReply, error) {
	var out *api.PersonnelImportGroupsReply
	err := s.fileWork(ctx, q.GetObjectId(), false, func(x *importSession) error {
		b, err := x.applyBatch(q)
		if err != nil {
			return err
		}
		gs, err := x.groups(b)
		// 仅在此批次的授权范围读取回执。
		if err != nil {
			return err
		}
		out, err = x.receipts(b, gs)
		return err
	})
	return out, err
}

// receipts 查询工作表行数时不读取单元格和原始键。
func (x *importSession) receipts(b *ent.HcmPerBatch, gs groupList) (*api.PersonnelImportGroupsReply, error) {
	ids := make([]int64, len(gs))
	for i, g := range gs {
		ids[i] = g.ID
	}
	var owners []int64
	err := x.Tx.HcmPerItem.Query().Where(hcmperitem.TenantID(b.TenantID), hcmperitem.BookID(b.BookID),
		hcmperitem.GroupIDIn(ids...)).Unique(false).Select(hcmperitem.FieldGroupID).Scan(x.ctx, &owners)
	if err != nil {
		return nil, err
	}
	return x.groupReplies(b, gs, owners)
}

// groupReplies 每个独立组仅返回一次。
func (x *importSession) groupReplies(b *ent.HcmPerBatch, gs groupList, owners []int64) (*api.PersonnelImportGroupsReply, error) {
	count := map[int64]uint32{}
	// 同人多行仍只有一张业务原单。
	for _, id := range owners {
		count[id]++
	}
	out := &api.PersonnelImportGroupsReply{State: b.State}
	for _, g := range gs {
		out.Groups = append(out.Groups, groupReceipt(g, count[g.ID]))
	}
	return out, nil
}

// groupReceipt 未选择和缺少证据保持不同状态。
func groupReceipt(g *ent.HcmPerGroup, n uint32) *api.PersonnelImportGroup {
	v := &api.PersonnelImportGroup{Key: g.GroupKey, State: g.State, Rows: n}
	if g.CaseID != nil && g.RevisionID != nil {
		v.CaseId, v.RevisionId = fmt.Sprint(*g.CaseID), fmt.Sprint(*g.RevisionID)
	}
	if g.IssueCode != nil {
		v.Issue = *g.IssueCode
	}
	return v
}
