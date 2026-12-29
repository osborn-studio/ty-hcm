// 同一授权门店内批量查岗位与有效上级，沿用发单名册和任职规则。
package perstore

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	job "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	post "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	seg "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	pos "go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"slices"
	"strconv"
)

// PostOptions 仅含当日有效且属于本公司的岗位。
func (q Lookup) PostOptions(ctx context.Context, db *ent.Client, company string) ([]*ent.HcmPerPostVersion, error) {
	org, err := strconv.ParseInt(q.Store, 10, 64)
	if err != nil {
		return nil, err
	}
	rows, err := q.currentRoster(db).Where(post.OrgID(org), post.CompanyKey(company), post.EmployerKey(company)).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	// 按发单要求过滤被停用或移到别处的岗位。
	filters := make([]predicate.Position, 0, len(rows))
	for _, r := range rows {
		filters = append(filters, pos.And(pos.ID(uint32(r.PositionID)), pos.OrgUnitID(uint32(r.DepartmentID)), pos.Code(r.PositionKey)))
	}
	ids, err := db.Position.Query().Where(pos.TenantID(uint32(q.Tenant)), pos.StatusEQ(pos.StatusOn), pos.DeletedAtIsNil(), pos.Or(filters...)).IDs(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rows, func(r *ent.HcmPerPostVersion) bool { return !slices.Contains(ids, uint32(r.PositionID)) }), nil
}

// ManagerOptions 每个岗位只收集当日唯一有效的实际任职。
func (q Lookup) ManagerOptions(ctx context.Context, db *ent.Client, posts []*ent.HcmPerPostVersion, names map[string]string) (map[string][]string, error) {
	if len(posts) == 0 {
		return nil, nil
	}
	filters := make([]predicate.HcmPerSegment, 0, len(posts))
	for _, r := range posts {
		filters = append(filters, q.managerSegment(r))
	}
	// 先批量取得符合任一候选岗位的任职。
	rows, err := db.HcmPerSegment.Query().Where(seg.Or(filters...)).Order(ent.Asc(seg.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.EmploymentID)
	}
	jobs, err := q.eligibleJobs(db, posts[0].EmployerKey, 0).Where(job.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	return managerKeys(ctx, db, jobs, managerBatch{rows, names})
}

// managerKeys 多个任职段不能拼成一个上级选择。
func managerKeys(ctx context.Context, db *ent.Client, jobs []*ent.HcmPerEmployment, batch managerBatch) (map[string][]string, error) {
	rows, names := batch.rows, batch.names
	ids := make([]int64, 0, len(jobs))
	byJob := map[int64]int64{}
	for _, j := range jobs {
		ids = append(ids, j.PersonID)
		byJob[j.ID] = j.PersonID
	}
	people, err := db.HcmPerPerson.Query().Where(person.IDIn(ids...)).Select(person.FieldID, person.FieldPersonKey, person.FieldDisplayName).All(ctx)
	if err != nil {
		return nil, err
	}
	// 人员键供后续发单复核，不带个人资料。
	keys := map[int64]string{}
	for _, p := range people {
		keys[p.ID] = p.PersonKey
		names[p.PersonKey] = p.DisplayName
	}
	return groupManagers(rows, byJob, keys), nil
}

// groupManagers 保持任职顺序并排除同一岗位内的歧义段。
func groupManagers(rows []*ent.HcmPerSegment, jobs map[int64]int64, keys map[int64]string) map[string][]string {
	counts := map[string]int{}
	for _, r := range rows {
		counts[fmt.Sprint(r.EmploymentID, "/", r.PositionKey)]++
	}
	out := map[string][]string{}
	// 只有唯一段可以用于发单。
	for _, r := range rows {
		key := keys[jobs[r.EmploymentID]]
		if key != "" && counts[fmt.Sprint(r.EmploymentID, "/", r.PositionKey)] == 1 {
			out[r.PositionKey] = append(out[r.PositionKey], key)
		}
	}
	return out
}

// managerBatch 将本批授权的任职与姓名映射放在一起。
type managerBatch struct {
	rows  []*ent.HcmPerSegment // 参与选择的任职
	names map[string]string    // 同一批人员的姓名
}

// EntryScopePosts 仅读取获权门店在核准名册中的归属。
func (q Lookup) EntryScopePosts(ctx context.Context, db *ent.Client, stores []int64) ([]*ent.HcmPerPostVersion, error) {
	return q.currentRoster(db).Where(post.OrgIDIn(stores...)).Select(post.FieldCompanyKey, post.FieldEmployerKey, post.FieldOrgID).All(ctx)
}
