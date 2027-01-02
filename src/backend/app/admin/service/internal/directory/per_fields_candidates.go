// 在办步骤按实际职责、单据、原绑定和同一份现行许可逐项核对。
package directory

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// fieldStep 对应当前可办理的一个具体动作。
type fieldStep struct {
	action string   // 权限目录动作
	state  string   // 当前办理状态
	node   string   // 流程节点或空
	flow   string   // 审批或核对
	fields []string // 只读依据
	writes []string // 此步骤必须能改的叶子
	maker  string   // 原经办人
}

// candidates 原指派、核对和实际送审池各自独立，不能拼资格。
func (x *fieldQueue) candidates(row *ent.HcmPerDocket, people map[string]bool) bool {
	tasks, reviews := x.tasks[row.RevisionID], x.reviews[row.RevisionID]
	// 已接入真实流程的池化任务和待提交登记只认真实原单当前的办理来源。
	if x.pooled(row, tasks) {
		return x.realSources(row, people)
	}
	for _, task := range tasks {
		if !x.taskCandidates(row, task, people) {
			return false
		}
	}
	// 核对任务有自己的候选组，不得借用送审池的办理人。
	for _, review := range reviews {
		if !x.reviewCandidates(row, review, people) {
			return false
		}
	}
	if len(tasks)+len(reviews) > 0 {
		return true
	}
	return x.docketCandidates(row, people)
}

// taskCandidates 旧单不重选角色。接收只核四项，审批须同时看到姓名、证件、照片和工资。
func (x *fieldQueue) taskCandidates(row *ent.HcmPerDocket, t *ent.HcmTask, people map[string]bool) bool {
	step := fieldStep{action: "approve", node: t.NodeCode, state: "APPROVING", flow: "approve", fields: []string{"name", "identity.number", "identity.photo", "salary"}, maker: x.people[uint32(row.OwnerMember)]}
	if t.NodeCode == "receive" {
		step.action, step.flow, step.fields = "receive", "confirm", []string{"name", "staffNo", "date", "position"}
	}
	if t.BookID != row.BookID || step.maker == "" {
		return false
	}
	if t.PoolMode {
		return x.fromPool(row, step, fieldPool{task: t.ID, generation: t.Generation}, people)
	}
	if t.AssigneeMemberID == nil || t.AssigneeBindingID == nil {
		return false
	}
	return x.qualified(row, step, fieldMember{*t.AssigneeMemberID, *t.AssigneeBindingID}, people)
}

// reviewCandidates 只核与该类别相符的明细，未知类别不能推断。
func (x *fieldQueue) reviewCandidates(row *ent.HcmPerDocket, r *ent.HcmPerReview, people map[string]bool) bool {
	if r.BookID != row.BookID {
		return false
	}
	step := fieldStep{node: r.Kind, state: "VERIFY", flow: "review", maker: r.ActorKey}
	switch r.Kind {
	case "NAME", "CHECK_NAME", "SAME_NAME":
		step.action, step.fields = "checkName", []string{"name", "identity.number", "identity.photo"}
	case "CARD", "CHECK_CARD":
		// 核卡授权固定登记在 card 节点，单据类别不能当作节点。
		step.node = "card"
		step.action, step.fields = "checkCard", []string{"name", "bank.name", "bank.number", "bank.holder", "bank.photo"}
	default:
		return false
	}
	return x.fromPool(row, step, fieldPool{review: r.ID, generation: r.Generation}, people)
}

// fieldPool 只认一个当前代次。
type fieldPool struct {
	task       int64 // 审批任务
	review     int64 // 专项核对
	generation int32 // 当前代次
}

// fromPool 代次相同且未被收回、当前有效的成员才纳入。
func (x *fieldQueue) fromPool(row *ent.HcmPerDocket, step fieldStep, pool fieldPool, people map[string]bool) bool {
	anyOK := false
	for _, g := range x.pool {
		match := g.TaskID != nil && *g.TaskID == pool.task || g.ReviewID != nil && *g.ReviewID == pool.review
		if !match || g.Generation != pool.generation || g.BookID != row.BookID || x.people[uint32(g.MemberID)] != g.ActorKey {
			continue
		}
		if g.PrincipalKey != nil && (*g.PrincipalKey == step.maker || *g.PrincipalKey == row.SubjectKey) {
			continue
		}
		if x.qualified(row, step, fieldMember{g.MemberID, g.BindingID}, people) {
			anyOK = true
		}
	}
	return anyOK
}

// docketCandidates 非任务步骤核原经办或当前合法的本人、到岗确认人。
func (x *fieldQueue) docketCandidates(row *ent.HcmPerDocket, people map[string]bool) bool {
	step := docketStep(row)
	if step.action == "" {
		return false
	}
	if step.action != "selfFill" && step.action != "arrival" {
		return x.qualified(row, step, fieldMember{row.OwnerMember, row.OwnerBindingID}, people)
	}
	anyOK := false
	for id, m := range x.team.Members {
		if x.qualified(row, step, fieldMember{int64(id), m.BindingID}, people) {
			anyOK = true
		}
	}
	return anyOK
}

// docketStep 在办阶段不接受客户端自报动作或必需项。
func docketStep(row *ent.HcmPerDocket) fieldStep {
	step := fieldStep{state: row.Stage}
	switch row.Stage {
	case "VERIFY":
		step.action, step.fields, step.writes = "verify", []string{"name", "identity.kind", "identity.number", "identity.photo"}, []string{"verification"}
	case "FILL", "SUPPLEMENT", "RETURNED":
		step.action = "proxyFill"
		if row.FillMode == "SELF" {
			step.action = "selfFill"
		}
		// 可补交字段只认当前登记的白名单，读取失败不能授予整表写权。
		if json.Unmarshal(row.AllowedFields, &step.writes) != nil || len(step.writes) == 0 {
			return fieldStep{}
		}
	case "ARRIVAL":
		step.action, step.node, step.flow = "arrival", "arrival", "submit"
		step.fields, step.writes = per.ArrivalFields(), []string{"arrivalDate", "absenceReason"}
	case "INIT", "ARRANGE":
		step.action, step.state, step.writes = "arrange", "FILL", []string{"company", "department", "store", "position", "date", "relation", "salary", "payGroup"}
	}
	return step
}

// fieldMember 当前绑定不得借其他账号的权限。
type fieldMember struct {
	member  int64 // 企业成员
	binding int64 // 原绑定
}

// qualified 人员计数按归并根去重，不向客户端返回身份。
func (x *fieldQueue) qualified(row *ent.HcmPerDocket, step fieldStep, who fieldMember, people map[string]bool) bool {
	m := x.team.Members[uint32(who.member)]
	key := x.people[uint32(who.member)]
	if m == nil || int64(m.MembershipID) != who.member || m.BindingID != who.binding || key == "" || step.maker == key {
		return false
	}
	if !x.atStore(row, step, m, false) {
		return false
	}
	if row.OtherOrgID != nil && !x.atStore(row, step, m, true) {
		return false
	}
	people[key] = true
	return true
}

// storeMatrix 只有本次改版的一侧使用拟发布设置。即使同店，另一雇主仍按自己的现行版办理。
func (x *fieldQueue) storeMatrix(row *ent.HcmPerDocket, receiving bool) (int64, per.FieldMatrix, bool) {
	company, org := row.CompanyKey, row.OrgID
	if receiving {
		company, org = x.targets[row.RevisionID], *row.OtherOrgID
	}
	if x.usesFields(company, org) {
		return org, x.next, true
	}
	old, ok := x.fieldPlan.versions.Resolve(company, org)
	return org, old.Matrix, ok
}

// atStore 双店分别核对实际生效矩阵及个人完整授权。
func (x *fieldQueue) atStore(row *ent.HcmPerDocket, step fieldStep, m *scopeproof.Colleague, receiving bool) bool {
	org, matrix, ok := x.storeMatrix(row, receiving)
	if !ok || !step.available(matrix) {
		return false
	}
	q := policy.Request{Tenant: x.tenant, Book: row.BookID, Member: int64(m.MembershipID), Actor: x.people[m.MembershipID],
		Menu: "personnel", Action: step.action, Node: step.node, Flow: step.flow, State: step.state, Maker: step.maker, Date: x.day, At: x.Now}
	if row.EffectiveOn != nil {
		q.Date = row.EffectiveOn.Format(time.DateOnly)
	}
	return x.canActAt(m, step, q, fieldSubject{fieldPerson(row.SubjectKey, x.aliases), fmt.Sprint(org), matrix})
}

// available 原件不可退化为结论，写权限不能退为查看。
func (s fieldStep) available(matrix per.FieldMatrix) bool {
	for _, key := range s.fields {
		if !matrix.Allows(s.action, key, false) {
			return false
		}
	}
	for _, key := range s.writes {
		if !matrix.Allows(s.action, key, true) {
			return false
		}
	}
	return true
}

// fieldSubject 已核对的当事人和业务门店。
type fieldSubject struct {
	subject string          // 当事人
	store   string          // 业务门店键
	matrix  per.FieldMatrix // 门店实际生效值
}

// canActAt 角色或直授必须单份完整，不按角色名推断资格。
func (x *fieldQueue) canActAt(m *scopeproof.Colleague, s fieldStep, q policy.Request, target fieldSubject) bool {
	items := personnelItems(x.team.Catalog)
	for _, r := range m.Rows {
		item := items[r.ItemID]
		// 目录登记对外名，与实际办理使用同一份换算。
		if !profileCatalogAction(item.Action, q.Action) || r.Kind != "STORE" || r.Key != target.store || r.Group != "" || !matchesRosterLeaf(item, r) {
			continue
		}
		// 把节点、用途和状态限定在当前授权内，不能从其他授予补足。
		profile, err := scopecatalog.NormalizeProfile(item.Profile)
		if err != nil || profile.Node != q.Node || profile.Flow != q.Flow || !slices.Contains(profile.States, q.State) {
			continue
		}
		g := rosterPermit{Row: r, Action: q.Action, State: q.State, Fields: profile.Fields}.grant(q)
		g.Flow, g.Node = profile.Flow, profile.Node
		q.Objects = g.Objects
		if s.allowed(target, q, g) {
			return true
		}
	}
	return false
}

// allowed 共用资料授权和明确拒绝判定，预检只构造叶子形状，不加载个人内容。
func (s fieldStep) allowed(target fieldSubject, q policy.Request, g policy.Grant) bool {
	a := per.FieldAccess{Subject: target.subject, Fillable: s.writes, UpdateMask: s.writes}
	if len(s.writes) > 0 {
		a.Data = map[string]any{}
		for _, key := range s.writes {
			putFieldLeaf(a.Data, key)
		}
		if s.action == "verify" {
			a.Sources = s.fields
		}
	} else {
		q.Fields = s.reads()
	}
	return a.AllowsVersion(q, []policy.Grant{g}, target.matrix)
}

// reads 原件只接受明确的原件权限。
func (s fieldStep) reads() map[string]string {
	fields := map[string]string{}
	for _, key := range s.fields {
		fields[key] = "read"
	}
	// 原件用途独立核验。
	for _, key := range []string{"identity.photo", "bank.photo"} {
		if fields[key] != "" {
			fields[key] = "original"
		}
	}
	return fields
}

// putFieldLeaf 仅作未赋值的形状检查。
func putFieldLeaf(data map[string]any, key string) {
	prefix, child, nested := strings.Cut(key, ".")
	if !nested {
		data[key] = nil
		return
	}
	if data[prefix] == nil {
		data[prefix] = map[string]any{}
	}
	data[prefix].(map[string]any)[child] = nil
}
