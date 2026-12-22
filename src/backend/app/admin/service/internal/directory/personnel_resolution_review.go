// 在同一业务事务按稳定顺序核对受影响身份的实际依赖。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// identityChange 仅保留本次锁内查出的实体。
type identityChange struct {
	*termChange                                 // 持有企业锁的工作单
	r                 *perstore.ResolutionProof // 已批准原件
	from, to, subject *ent.HcmPerPerson         // 原归属、新归属、被合并的档案
	number            *ent.HcmPerIdentifier     // 仅工号更正存在
	prior             []*ent.HcmPerResolution   // 拆分对应的完整合并清单
	withdraw          []accountwrite.Input      // 逐个核清的原账号
	digest            string                    // 依赖版本摘要
}

// reviewResolution 禁止在核准原件缺失时自行推定同一人。
func (v *termChange) reviewResolution() error {
	c := &identityChange{termChange: v, r: v.proof.Resolution}
	v.correction = c
	for _, check := range []func() error{c.reviewPeople, c.relationships, c.identifiers, c.linkOriginal} {
		if err := check(); err != nil {
			return err
		}
	}
	if v.proof.Value == "NUMBER" {
		return nil
	}
	// 只处理明确核准的已封存引用。
	if err := c.bindingReview(); err != nil {
		return err
	}
	for _, key := range c.r.Sealed {
		c.impact("HANDOFF", key)
	}
	return c.validatePrior()
}

// reviewPeople 跨账套或缺少任一实际人员时一律拒绝。
func (c *identityChange) reviewPeople() error {
	r := c.r
	rows, err := c.Tx.HcmPerPerson.Query().Where(hcmperperson.TenantID(c.q.Tenant), hcmperperson.OriginBookID(c.q.Book),
		hcmperperson.PersonNoIn(r.From, r.To)).Order(ent.Asc(hcmperperson.FieldID)).ForUpdate().All(c.ctx)
	if err != nil {
		return err
	}
	c.digest = orgDigest(rows)
	return c.selectPair(rows)
}

// selectPair 缺少任一方都不能展示其他信息。
func (c *identityChange) selectPair(rows []*ent.HcmPerPerson) error {
	r := c.r
	for _, p := range rows {
		if p.PersonNo == r.From {
			c.from = p
		}
		if p.PersonNo == r.To {
			c.to = p
		}
	}
	// 不得根据返回结果推断缺失方。
	if c.from == nil || c.to == nil {
		return roles.ErrForbidden
	}
	return c.checkDirection()
}

// checkDirection 拆分只解除明确指向保留人的那份旧映射。
func (c *identityChange) checkDirection() error {
	c.r.FromKey, c.r.ToKey = c.from.PersonKey, c.to.PersonKey
	c.subject = c.from
	if c.from.State != "ACTIVE" {
		return roles.ErrConflict
	}
	// 拆分保留人必须与现有归属一致。
	if c.proof.Value == "SPLIT" {
		c.subject = c.to
		if c.to.CanonicalID == nil || *c.to.CanonicalID != c.from.ID {
			return roles.ErrConflict
		}
	} else if c.to.State != "ACTIVE" {
		return roles.ErrConflict
	}
	if c.job.PersonID != c.subject.ID {
		return roles.ErrConflict
	}
	return c.reviewAliases()
}

// reviewAliases 发生变更的人员不得另有未核清的下级别名。
func (c *identityChange) reviewAliases() error {
	if c.proof.Value == "NUMBER" {
		return nil
	}
	aliases, err := c.approvalAliases()
	if err != nil {
		return err
	}
	_, err = perstore.ResolutionAliases(aliases, c.r.FromKey, c.r.ToKey, c.proof.Value)
	return err
}

// relationships 原始雇佣只追加映射，不重写原人或原批准号。
func (c *identityChange) relationships() error {
	rows, err := c.Tx.HcmPerEmployment.Query().Where(hcmperemployment.TenantID(c.q.Tenant),
		hcmperemployment.PersonIDIn(c.from.ID, c.to.ID)).Order(ent.Asc(hcmperemployment.FieldID)).ForUpdate().All(c.ctx)
	if err != nil {
		return err
	}
	c.digest = orgDigest(c.digest, rows)
	if err := c.indexJobs(rows); err != nil {
		return err
	}
	return c.priorHandoffs(rows)
}

// indexJobs 以雇佣主键关联所有任职。
func (c *identityChange) indexJobs(rows []*ent.HcmPerEmployment) error {
	jobs := map[int64]*ent.HcmPerEmployment{}
	ids := make([]int64, 0, len(rows))
	// 受控来源只核准本雇主和指定的门店。
	for _, j := range rows {
		if j.OriginBookID != c.q.Book || j.EmployerKey != c.proof.Company {
			return roles.ErrForbidden
		}
		jobs[j.ID] = j
		ids = append(ids, j.ID)
		if c.affects(j) {
			c.impact("EMPLOYMENT", fmt.Sprint(j.ID))
		}
	}
	return c.assignments(jobs, ids)
}

// affects 仅被合并一方的事实需要反向索引。
func (c *identityChange) affects(j *ent.HcmPerEmployment) bool {
	return c.proof.Value != "NUMBER" && j.PersonID == c.subject.ID
}

// assignments 全量核对历史任职边界，拒绝跨店扩大范围。
func (c *identityChange) assignments(jobs map[int64]*ent.HcmPerEmployment, ids []int64) error {
	rows, err := c.Tx.HcmPerSegment.Query().Where(hcmpersegment.TenantID(c.q.Tenant),
		hcmpersegment.EmploymentIDIn(ids...)).Order(ent.Asc(hcmpersegment.FieldID)).ForShare().All(c.ctx)
	if err != nil {
		return err
	}
	c.digest = orgDigest(c.digest, rows)
	return c.verifySegments(rows, jobs)
}

// verifySegments 至少要能核实双方在店任职。
func (c *identityChange) verifySegments(rows []*ent.HcmPerSegment, jobs map[int64]*ent.HcmPerEmployment) error {
	var ids []int64
	seen := map[int64]bool{}
	for _, s := range rows {
		if s.OriginBookID != c.q.Book || fmt.Sprint(s.OrgID) != c.proof.Store {
			return roles.ErrForbidden
		}
		j := jobs[s.EmploymentID]
		seen[j.PersonID] = true
		if c.affects(j) {
			c.impact("SEGMENT", fmt.Sprint(s.ID))
			ids = append(ids, s.ID)
		}
	}
	// 无任职依据时无权透出另一方。
	if !seen[c.from.ID] || !seen[c.to.ID] {
		return roles.ErrForbidden
	}
	return c.affectedSeats(ids)
}

// impact 前后像用永久号定位，内部人员键不作为外部证件。
func (c *identityChange) impact(kind, key string) {
	r := c.r
	r.Impact = append(r.Impact, perstore.ResolutionImpact{Kind: kind, Key: key, Before: "person:" + r.From, After: "person:" + r.To, Old: r.From, New: r.To})
}
