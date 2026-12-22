// 批量读取企业内核准来源、历史号码及姓名相同的人员。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/per"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
)

// activeID 归属段终点不含当日。
func activeID(day time.Time) predicate.HcmPerIdentifier {
	return id.And(id.ValidFromLTE(day), id.Or(id.ValidUntilIsNil(), id.ValidUntilGT(day)))
}

// identifiers 工号使用旧公司和观察日，其余归属按查重业务日读取。
func (s sourceSnapshot) identifiers(ctx context.Context, db *ent.Client) ([]*ent.HcmPerIdentifier, error) {
	e := s.row
	conditions := []predicate.HcmPerIdentifier{
		id.And(id.Kind("VERIFIED"), id.Namespace(e.DocumentType), id.ValueKey(e.Verified), activeID(s.Day)),
		id.And(id.Kind("EXTERNAL"), id.Namespace(s.scope.Company), id.SourceKey(s.scope.Domain), id.ValueKey(e.External), activeID(s.Day)),
	}
	// 旧号缺少原公司或日期在来源校验时即拒绝。
	if e.StaffNo != "" {
		day, err := time.Parse(time.DateOnly, e.Observed)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, id.And(id.Kind("STAFF"), id.Namespace(e.OriginalCompany), id.ValueKey(e.StaffNo), activeID(day)))
	}
	return db.HcmPerIdentifier.Query().Where(id.TenantID(s.Tenant), id.ReplacedByIsNil(), id.Or(conditions...)).All(ctx)
}

// lookup 查询同一企业全部候选。名称只能作为人工核对线索。
func (s sourceSnapshot) lookup(ctx context.Context, db *ent.Client) (matches, error) {
	ids, err := s.identifiers(ctx, db)
	if err != nil {
		return matches{}, err
	}
	keys := make([]int64, 0, len(ids))
	// 将归属命中合为一次人员查询。
	for _, v := range ids {
		keys = append(keys, v.PersonID)
	}
	e := s.row
	people, err := db.HcmPerPerson.Query().Where(person.TenantID(s.Tenant),
		person.Or(person.IDIn(keys...), person.DisplayName(e.Name), person.PersonNo(e.PersonNo))).Order(ent.Asc(person.FieldID)).Limit(101).All(ctx)
	if err != nil {
		return matches{}, err
	}
	return s.classify(ids, people), nil
}

// matches 仅供事务内决策使用，不能直接序列化返回。
type matches struct {
	outcome     string                  // 内部分型
	people      []*ent.HcmPerPerson     // 全部命中，投影前逐条检查权限
	identifiers []*ent.HcmPerIdentifier // 命中的号码及原依据
}

// classify 强证据优先，工号、重名均不足以自动认领。
func (s sourceSnapshot) classify(ids []*ent.HcmPerIdentifier, people []*ent.HcmPerPerson) matches {
	strong, weak := identityEvidence(ids)
	// 明示已有永久号却无法回读时，禁止按新人建档。
	found := s.row.PersonNo == ""
	for _, p := range people {
		if p.PersonNo == s.row.PersonNo {
			strong = append(strong, p.ID)
			found = true
		}
		if p.DisplayName == s.row.Name {
			weak = append(weak, p.ID)
		}
	}
	// 明确的永久号不存在时，覆盖普通匹配结论。
	state, _ := per.ClassifyMatch(strong, weak)
	if !found {
		state = "CONFLICT"
	}
	return matches{state, people, ids}
}

// identityEvidence 工号仅作为弱候选，核验标识和核准外部键按强证据核对。
func identityEvidence(ids []*ent.HcmPerIdentifier) ([]int64, []int64) {
	var strong, weak []int64
	for _, v := range ids {
		if v.Kind == "STAFF" {
			weak = append(weak, v.PersonID)
		} else {
			strong = append(strong, v.PersonID)
		}
	}
	return strong, weak
}
