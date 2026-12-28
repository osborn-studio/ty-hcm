// 启用名单没有入职原单的办成状态。按企业、人员建档修订和完整采用凭据批量关联。
package data

import (
	"context"
	"fmt"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	x "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperitem"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/roles"
)

// nameOpening 保存核准名单可追溯的办成链，不含姓名、号码或工资。
type nameOpening struct {
	Person       int64  // 建档人
	Docket       int64  // 原名单单据
	Line         int64  // 物理明细
	LineVersion  int64  // 明细版本
	GroupID      int64  // 实际采用的组
	GroupVersion int64  // 组版本
	Execution    int64  // 执行
	Effect       int64  // 生效凭据
	Evidence     int64  // 独立核准凭据
	Result       string // 执行及生效指向的同组引用
}

// nameArchives 入职单按已办成人员关联，启用名单按实际执行关联。查询顺序不依赖候选数量。
func nameArchives(ctx context.Context, tx *ent.Tx, tenant int64, people []*ent.HcmPerPerson) ([]*ent.HcmPerDocket, map[int64]nameOpening, error) {
	ids, revs := make([]int64, 0, len(people)), make([]int64, 0, len(people))
	for _, person := range people {
		ids = append(ids, person.ID)
		revs = append(revs, person.RevisionID)
	}
	docs, err := tx.HcmPerDocket.Query().Where(d.TenantID(tenant), d.Or(d.And(d.Kind("ENTRY"), d.Stage("APPLIED"), d.PersonIDIn(ids...)),
		d.And(d.Kind("REVIEW"), d.RevisionIDIn(revs...)))).Order(d.ByRevisionID(), d.ByID()).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	// 只有名单原单才需要核准链，不拿 ENTRY 的人员号冒充。
	return bindNameOpenings(ctx, tx, docs, ids)
}

// bindNameOpenings 关联仅在当前快照生效，不补写名单原单。
func bindNameOpenings(ctx context.Context, tx *ent.Tx, docs []*ent.HcmPerDocket, ids []int64) ([]*ent.HcmPerDocket, map[int64]nameOpening, error) {
	var revs []int64
	for _, doc := range docs {
		if doc.Kind == "REVIEW" {
			revs = append(revs, doc.RevisionID)
		}
	}
	if len(revs) == 0 {
		return docs, nil, nil
	}
	// 整批核实明细、核准、组和实际生效指向。
	var rows []nameOpening
	err := tx.HcmPerImportLine.Query().Where(l.TenantID(docs[0].TenantID), l.RevisionIDIn(revs...), l.State("APPLIED")).
		Modify(func(s *sql.Selector) { openingLink(s, ids) }).Scan(ctx, &rows)
	if err != nil {
		return nil, nil, err
	}
	return matchNameOpenings(docs, rows)
}

// matchNameOpenings 不能回退到无法证明归属的旧单，多个有效明细也不能任选。
func matchNameOpenings(docs []*ent.HcmPerDocket, rows []nameOpening) ([]*ent.HcmPerDocket, map[int64]nameOpening, error) {
	found := map[int64]nameOpening{}
	for _, v := range rows {
		if found[v.Docket].Person != 0 || v.Result != fmt.Sprintf("group:%d", v.GroupID) {
			return nil, nil, roles.ErrConflict
		}
		found[v.Docket] = v
	}
	// 单据只用于读取，补入已核实的人员定位。
	for _, doc := range docs {
		if doc.Kind != "REVIEW" {
			continue
		}
		id := found[doc.ID].Person
		if id <= 0 || doc.PersonID != nil && *doc.PersonID != id {
			return nil, nil, roles.ErrConflict
		}
		doc.PersonID = &id
	}
	return docs, found, nil
}

// openingLink 同一企业、账套、修订和人员键，且建档凭据必须就是本次独立核准的证据。
func openingLink(s *sql.Selector, ids []int64) {
	doc, person := sql.Table(d.Table), sql.Table(p.Table)
	s.Join(doc).OnP(openingRevision(s, doc)).Join(person).OnP(sql.And(sql.ColumnsEQ(person.C(p.FieldTenantID), s.C(l.FieldTenantID)),
		sql.ColumnsEQ(person.C(p.FieldOriginBookID), s.C(l.FieldBookID)), sql.ColumnsEQ(person.C(p.FieldRevisionID), s.C(l.FieldRevisionID))))
	values := make([]any, len(ids))
	for j, id := range ids {
		values[j] = id
	}
	s.Where(sql.And(sql.In(person.C(p.FieldID), values...), sql.EQ(doc.C(d.FieldKind), "REVIEW"), sql.ColumnsEQ(doc.C(d.FieldCaseID), s.C(l.FieldCaseID)),
		sql.ColumnsEQ(s.C(l.FieldSourceBookID), s.C(l.FieldBookID)), sql.ColumnsEQ(doc.C(d.FieldCompanyKey), s.C(l.FieldCompanyKey)),
		sql.ColumnsEQ(doc.C(d.FieldSubjectKey), s.C(l.FieldSubjectKey)), sql.ColumnsEQ(person.C(p.FieldPersonKey), s.C(l.FieldSubjectKey))))
	// 前端不可声明任何一项定位。
	s.Select(sql.As(person.C(p.FieldID), "person"), sql.As(doc.C(d.FieldID), "docket"), sql.As(s.C(l.FieldID), "line"), sql.As(s.C(l.FieldVersion), "lineversion"))
	group := openingGroupLink(s)
	openingApprovalLink(s, person, group)
	openingExecutionLink(s, doc, group)
}

// openingRevision 共用同租户、同账、同一原修订的关联条件。
func openingRevision(s *sql.Selector, t *sql.SelectTable) *sql.Predicate {
	return sql.And(sql.ColumnsEQ(t.C(l.FieldTenantID), s.C(l.FieldTenantID)), sql.ColumnsEQ(t.C(l.FieldBookID), s.C(l.FieldBookID)),
		sql.ColumnsEQ(t.C(l.FieldRevisionID), s.C(l.FieldRevisionID)))
}

// openingGroupLink 已采用组须指向原明细的批次和原单。
func openingGroupLink(s *sql.Selector) *sql.SelectTable {
	group := sql.Table(g.Table)
	s.Join(group).OnP(openingRevision(s, group))
	s.Where(sql.And(sql.ColumnsEQ(group.C(g.FieldID), s.C(l.FieldGroupID)), sql.ColumnsEQ(group.C(g.FieldBatchID), s.C(l.FieldBatchID)),
		sql.ColumnsEQ(group.C(g.FieldCaseID), s.C(l.FieldCaseID)), sql.EQ(group.C(g.FieldState), "APPLIED")))
	s.AppendSelect(sql.As(group.C(g.FieldID), "groupid"), sql.As(group.C(g.FieldVersion), "groupversion"))
	return group
}

// openingApprovalLink 核对人、命令和建档凭据来自同一次复核。
func openingApprovalLink(s *sql.Selector, person, group *sql.SelectTable) {
	review, proof := sql.Table(r.Table), sql.Table(ev.Table)
	s.Join(review).OnP(openingRevision(s, review)).Join(proof).OnP(openingRevision(s, proof))
	s.Where(sql.And(sql.ColumnsEQ(review.C(r.FieldID), s.C(l.FieldReviewID)), sql.EQ(review.C(r.FieldKind), "REVIEW"), sql.EQ(review.C(r.FieldState), "APPROVED"),
		sql.EQ(review.C(r.FieldVerdict), "APPROVED"), sql.ColumnsEQ(review.C(r.FieldObjectKey), group.C(g.FieldGroupKey)),
		sql.ColumnsEQ(review.C(r.FieldProofID), proof.C(ev.FieldID)), sql.ColumnsEQ(review.C(r.FieldCheckCommandID), proof.C(ev.FieldCommandID)),
		sql.ColumnsEQ(review.C(r.FieldCheckActorKey), proof.C(ev.FieldActorKey)), sql.EQ(proof.C(ev.FieldEventKey), "REVIEW"),
		sql.ColumnsEQ(person.C(p.FieldProofRef), proof.C(ev.FieldDigest))))
	s.AppendSelect(sql.As(proof.C(ev.FieldID), "evidence"))
}

// openingExecutionLink 真实执行与生效记录必须一致，不能拿同企业其他名单的成功记录代用。
func openingExecutionLink(s *sql.Selector, doc, group *sql.SelectTable) {
	run, effect, origin := sql.Table(x.Table), sql.Table(f.Table), sql.Table(c.Table)
	// 补缺与首次启用共用原案的对象键，复核组键不能代替执行键。
	s.Join(origin).OnP(sql.And(sql.ColumnsEQ(origin.C(c.FieldTenantID), doc.C(d.FieldTenantID)),
		sql.ColumnsEQ(origin.C(c.FieldBookID), doc.C(d.FieldBookID)), sql.ColumnsEQ(origin.C(c.FieldID), doc.C(d.FieldCaseID)),
		sql.ColumnsEQ(origin.C(c.FieldCompanyKey), doc.C(d.FieldCompanyKey)), sql.EQ(origin.C(c.FieldBusinessCode), "PER")))
	s.Join(run).OnP(openingRevision(s, run)).Join(effect).OnP(openingRevision(s, effect))
	s.Where(sql.And(sql.EQ(run.C(x.FieldHandlerCode), "PER_OPENING"), sql.EQ(run.C(x.FieldState), "APPLIED"),
		sql.ColumnsEQ(run.C(x.FieldInputDigest), doc.C(d.FieldBasisDigest)), sql.ColumnsEQ(run.C(x.FieldEffectKey), origin.C(c.FieldObjectKey)),
		sql.ColumnsEQ(effect.C(f.FieldExecutionID), run.C(x.FieldID)), sql.ColumnsEQ(effect.C(f.FieldResultRef), run.C(x.FieldResultRef)),
		sql.ColumnsEQ(effect.C(f.FieldDigest), group.C(g.FieldDigest)), sql.EQ(effect.C(f.FieldSourceSystem), "PER"), sql.EQ(effect.C(f.FieldSourceKind), "OPENING")))
	s.AppendSelect(sql.As(run.C(x.FieldID), "execution"), sql.As(effect.C(f.FieldID), "effect"), sql.As(run.C(x.FieldResultRef), "result"))
	openingItemLink(s, effect)
}

// openingItemLink 核实物理行的来源、版本、行号和组。
func openingItemLink(s *sql.Selector, effect *sql.SelectTable) {
	item := sql.Table(i.Table)
	s.Join(item).On(item.C(i.FieldID), s.C(l.FieldItemID))
	s.Where(sql.And(sql.ColumnsEQ(item.C(i.FieldTenantID), s.C(l.FieldTenantID)), sql.ColumnsEQ(item.C(i.FieldBookID), s.C(l.FieldBookID)),
		sql.ColumnsEQ(item.C(i.FieldGroupID), s.C(l.FieldGroupID)), sql.ColumnsEQ(item.C(i.FieldRowNo), s.C(l.FieldRowNo)),
		sql.ColumnsEQ(item.C(i.FieldSourceKind), effect.C(f.FieldSourceKind)), sql.ColumnsEQ(item.C(i.FieldSourceSystem), effect.C(f.FieldSourceSystem)),
		sql.ColumnsEQ(item.C(i.FieldSourceVersion), effect.C(f.FieldSourceVersion)), sql.ColumnsEQ(item.C(i.FieldSourceKey), effect.C(f.FieldSourceKey))))
}
