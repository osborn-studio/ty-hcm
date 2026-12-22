// 组、行、错误文件和完成状态一并提交。
package directory

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
	"slices"
)

// persistGroups 控制一条语句的参数量，批量回收关联键。
func (j *importRun) persistGroups(x *importSession, b *ent.HcmPerBatch) error {
	proof, err := x.proofs(j.groups)
	if err != nil {
		return err
	}
	j.original, err = x.originals(j.groups)
	if err != nil {
		return err
	}
	return j.saveGroups(x, proof)
}

// saveGroups 按固定块数写入一批已验证关联组。
func (j *importRun) saveGroups(x *importSession, proof applyProof) error {
	for groups := range slices.Chunk(j.groups, 800) {
		builds := make([]*ent.HcmPerGroupCreate, 0, len(groups))
		for _, g := range groups {
			builds = append(builds, j.groupRecord(x, g, proof))
		}
		// 由同一批次内的组键关联，禁止依赖返回顺序。
		saved, err := x.Tx.HcmPerGroup.CreateBulk(builds...).Save(x.ctx)
		if err != nil {
			return err
		}
		if err = j.items(x, groups, saved); err != nil {
			return err
		}
	}
	return nil
}

// groupRecord 错误组终止，尚无完整批准依据的组保留待核。
func (j *importRun) groupRecord(x *importSession, g perfile.Group, p applyProof) *ent.HcmPerGroupCreate {
	sum, ok := p.seal(g)
	b := x.Tx.HcmPerGroup.Create().SetTenantID(x.access.q.Tenant).SetBookID(x.Actor.BookID).
		SetBatchID(j.batch).SetGroupKey(g.Key).SetDigest(sum)
	if g.Issue != "" {
		return b.SetState("FAILED").SetIssueCode(g.Issue)
	}
	if !ok || j.cfg.Rule == "" {
		return b.SetState("PENDING").SetIssueCode("PROOF")
	}
	return b.SetState("ELIGIBLE")
}

// items 每一行都指向受控原件及独立业务组，不复制单元格。
func (j *importRun) items(x *importSession, groups []perfile.Group, saved []*ent.HcmPerGroup) error {
	ids := map[string]int64{}
	for _, v := range saved {
		ids[v.GroupKey] = v.ID
	}
	var items []*ent.HcmPerItemCreate
	for _, g := range groups {
		ref := j.reference(groupOrigin(g).Values["来源键"])
		// 同一组的全部行共享原业务版本。
		for _, r := range g.Rows {
			build, err := j.itemRecord(x, ids[g.Key], r, ref)
			if err != nil {
				return err
			}
			items = append(items, build)
		}
	}
	return x.saveItems(items)
}

// saveItems 即使单个组跨多条语句，任一失败仍回滚整个事务。
func (x *importSession) saveItems(items []*ent.HcmPerItemCreate) error {
	for chunk := range slices.Chunk(items, 800) {
		if err := x.Tx.HcmPerItem.CreateBulk(chunk...).Exec(x.ctx); err != nil {
			return err
		}
	}
	return nil
}

// itemRecord 仅保存来源摘要及安全错误码。
func (j *importRun) itemRecord(x *importSession, id int64, r perfile.Row, ref string) (*ent.HcmPerItemCreate, error) {
	if r.Issues == nil {
		r.Issues = []perfile.Issue{}
	}
	issues, err := json.Marshal(r.Issues)
	if err != nil {
		return nil, err
	}
	return x.Tx.HcmPerItem.Create().SetTenantID(x.access.q.Tenant).SetBookID(x.Actor.BookID).
		SetGroupID(id).SetSourceSystem(j.cfg.Source).SetSourceKind(r.Tab).SetSourceKey(sourceRef(r)).
		SetSourceVersion(orgDigest(r.Values["来源版本"])).SetSheetKey(r.Tab).SetRowNo(int32(r.Line)).
		SetDigest(r.Sum()).SetDataRef(ref).SetIssues(issues), nil
}

// sourceRef 来源记录身份独立于版本，异版冲突也能查到旧单。
func sourceRef(r perfile.Row) string { return orgDigest(r.Tab, r.Values["来源键"]) }
