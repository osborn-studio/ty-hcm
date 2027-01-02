// 从会话绑定找到本人的保留档案：归并关系一次取出后在内存里查到底，不逐级查库。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
)

// profileChain 已归并档案指向的下一份档案，目标缺失时记为零。
type profileChain map[int64]int64

// root 沿归并关系找到最终保留的档案，断开或成环时返回零。
func (c profileChain) root(id int64) int64 {
	for range len(c) + 1 {
		next, ok := c[id]
		if !ok {
			return id
		}
		id = next
	}
	return 0
}

// members 最终归到同一份档案的全部编号，含保留档案本身。
func (c profileChain) members(root int64) []int64 {
	out := []int64{root}
	for id := range c {
		if c.root(id) == root {
			out = append(out, id)
		}
	}
	return out
}

// person 返回本人的保留档案；没有绑定、没有建档或归并核不清时返回空，由调用方回答没有关联。
func (r *profileLoad) person() (*ent.HcmPerPerson, error) {
	if r.scope.Binding <= 0 {
		return nil, nil
	}
	row, err := r.db.HcmPersonBinding.Query().Where(b.ID(r.scope.Binding), b.EndedAtIsNil()).Select(b.FieldID, b.FieldPersonKey).Only(r.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 人员键只在本企业内查，其他企业的同名键不算本人。
	return r.archive(row.PersonKey)
}

// archive 一次取出本人原档案和本企业全部已归并档案的编号关系，不读取他人姓名。
func (r *profileLoad) archive(key string) (*ent.HcmPerPerson, error) {
	rows, err := r.db.HcmPerPerson.Query().Where(p.TenantID(r.tenant), p.Or(p.PersonKey(key), p.State("MERGED"))).
		Select(p.FieldID, p.FieldPersonKey, p.FieldState, p.FieldCanonicalID).All(r.ctx)
	if err != nil {
		return nil, err
	}
	var own int64
	r.merged = profileChain{}
	for _, row := range rows {
		if row.PersonKey == key {
			own = row.ID
		}
		if row.State == "MERGED" || row.CanonicalID != nil {
			r.merged[row.ID] = valueOf(row.CanonicalID)
		}
	}
	// 绑定了但还没有建档，属于正常情况，不记冲突。
	if own == 0 {
		return nil, nil
	}
	return r.kept(r.merged.root(own))
}

// kept 读取保留档案的姓名，目标不在用时按归并冲突处理。
func (r *profileLoad) kept(root int64) (*ent.HcmPerPerson, error) {
	row, err := r.db.HcmPerPerson.Query().Where(p.TenantID(r.tenant), p.ID(root), p.State("ACTIVE"), p.CanonicalIDIsNil()).
		Select(p.FieldID, p.FieldDisplayName).Only(r.ctx)
	if ent.IsNotFound(err) {
		r.conflict()
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.people = r.merged.members(row.ID)
	return row, nil
}

// supervisors 一次取出各份工作的上级姓名，上级档案已归并时取保留的那一份。
func (r *profileLoad) supervisors() error {
	bosses := map[int64]int64{}
	var ids []int64
	// 归并关系已在内存里，不必为上级再查一次。
	for id, w := range r.works {
		if boss := r.merged.root(valueOf(w.seg.SupervisorID)); boss > 0 {
			bosses[id] = boss
			ids = append(ids, boss)
		}
	}
	names, err := r.bossNames(ids)
	if err != nil {
		return err
	}
	// 上级没有设置或档案不在用时留空，不显示编号。
	for id, boss := range bosses {
		r.works[id].supervisor = names[boss]
	}
	return nil
}

// bossNames 只取在用档案的姓名，不读取上级的其他资料。
func (r *profileLoad) bossNames(ids []int64) (map[int64]string, error) {
	rows, err := r.db.HcmPerPerson.Query().Where(p.TenantID(r.tenant), p.IDIn(ids...), p.State("ACTIVE")).
		Select(p.FieldID, p.FieldDisplayName).All(r.ctx)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, row := range rows {
		names[row.ID] = row.DisplayName
	}
	return names, nil
}
