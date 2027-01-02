// 预查临时业务键，不用锁前内容授权或决定是否生效。送审和执行仍核实核准版本、摘要及人员归属。
package data

import (
	"context"
	"encoding/json"
	"strconv"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	q "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
)

// PERTermSource 受控来源键。只在未生成原单时从核准版本发现账号。
type PERTermSource struct {
	Key     string // 办理类别与来源行组成的政策键。
	Version int64  // 请求指定版本。
}

// termKeys 只取已批准来源或已落库载荷中的雇佣和档案编号。
type termKeys struct {
	Book string `json:"bookId"`       // 原账套。
	Job  string `json:"employmentNo"` // 原雇佣。
	Pair *struct {
		From string `json:"from"` // 原档案。
		To   string `json:"to"`   // 保留或拆回的档案。
	} `json:"resolution"` // 仅身份纠错有值。
}

// discoverTermSource 新建尚无修订，不使用会取共享锁的业务来源读取。主流程锁后仍完整验权。
func (s *PERApprovalScope) discoverTermSource(ctx context.Context, tx *ent.Tx) error {
	rows, err := tx.HcmPerPolicy.Query().Where(q.TenantID(s.Tenant), q.Kind("APPROVAL"), q.PolicyKey(s.Source.Key), q.RevisionNo(s.Source.Version)).
		Order(ent.Asc(q.FieldID)).Select(q.FieldSpec).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		var keys termKeys
		if json.Unmarshal(row.Spec, &keys) == nil {
			s.addTermKeys(keys)
		}
	}
	return nil
}

// revisionKeys 只解码登记键，不把待遇、原件或说明放入锁集合。
func (s *PERApprovalScope) revisionKeys(raw []byte) {
	var item struct{ Term *termKeys } // 原单中冻结的异动。
	if json.Unmarshal(raw, &item) == nil && item.Term != nil {
		s.addTermKeys(*item.Term)
	}
}

// addTermKeys 跨账套镜像只能扩大已查明的同企业实际根，来源自身不能指向另一账套。
func (s *PERApprovalScope) addTermKeys(keys termKeys) {
	if keys.Book != strconv.FormatInt(s.Book, 10) {
		return
	}
	if keys.Job != "" {
		s.jobs = append(s.jobs, keys.Job)
	}
	if keys.Pair != nil {
		s.numbers = append(s.numbers, keys.Pair.From, keys.Pair.To)
	}
}

// termAccounts 对原雇佣和身份变动的双方，先查真实人员与所有生效绑定的账号，再取账号锁。
func (s *PERApprovalScope) termAccounts(ctx context.Context, tx *ent.Tx) error {
	if len(s.jobs) == 0 && len(s.numbers) == 0 && len(s.people) == 0 {
		return nil
	}
	jobs, err := tx.HcmPerEmployment.Query().Where(e.TenantID(s.Tenant), e.EmploymentNoIn(s.jobs...)).
		Order(ent.Asc(e.FieldID)).Select(e.FieldID, e.FieldPersonID).All(ctx)
	if err != nil {
		return err
	}
	// 雇佣权限的实际使用账号可能与员工登录不同。
	for _, job := range jobs {
		s.people = append(s.people, job.PersonID)
		s.employments = append(s.employments, job.ID)
	}
	if err = s.findSubjects(ctx, tx); err != nil {
		return err
	}
	return s.accessAccounts(ctx, tx)
}

// findSubjects 在企业的实际档案上取稳定自然人键，不能在企业锁内补取这些账号。
func (s *PERApprovalScope) findSubjects(ctx context.Context, tx *ent.Tx) error {
	people, err := tx.HcmPerPerson.Query().Where(p.TenantID(s.Tenant), p.Or(p.IDIn(s.people...), p.PersonNoIn(s.numbers...))).
		Order(ent.Asc(p.FieldID)).Select(p.FieldID, p.FieldCanonicalID).All(ctx)
	if err != nil {
		return err
	}
	roots := make([]int64, 0, len(people))
	for _, person := range people {
		s.people = append(s.people, person.ID)
		roots = append(roots, rootOf(person))
	}
	// 合并过的人账号可能绑在保留档案上，离职结束登录前也要先锁到。
	keys, err := profileKeys(ctx, tx, s.Tenant, roots)
	if err != nil {
		return err
	}
	// 历史绑定保留原证，实际清退只会影响当前绑定。
	ids, err := tx.HcmPersonBinding.Query().Where(b.PersonKeyIn(keys...), b.EndedAtIsNil()).Order(ent.Asc(b.FieldID)).IDs(ctx)
	s.bindings = append(s.bindings, ids...)
	return err
}
