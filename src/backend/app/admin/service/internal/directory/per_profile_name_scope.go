// 姓名更正以更正员工和全部候选的实际门店核定一份完整的核对授权。
package directory

import (
	"fmt"
	"slices"
	"strconv"

	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// profileNameStores 从本次事务重新取得更正人的全部在职主店，补上已核候选门店。
func (t *approvalTicket) profileNameStores(op *perstore.Takeover) error {
	d := t.owners.docket
	if d.PersonID == nil || *d.PersonID <= 0 {
		return ErrConflict
	}
	works, err := (&ProfileSession{x: t.workSession}).Works(*d.PersonID, t.Now)
	if err != nil {
		return err
	}
	return includeProfileStores(op, works)
}

// includeProfileStores 工作缺少可核门店时不能只取剩余范围。
func includeProfileStores(op *perstore.Takeover, works []ProfileWork) error {
	if len(works) == 0 {
		return ErrConflict
	}
	for _, work := range works {
		id, err := strconv.ParseInt(work.Store, 10, 64)
		if err != nil || id <= 0 {
			return ErrConflict
		}
		op.Stores = append(op.Stores, id)
	}
	slices.Sort(op.Stores)
	op.Stores = slices.Compact(op.Stores)
	return nil
}

// scopedNameSources 派发、核看、送审和正式采用使用同一份范围判定。
func (t *approvalTicket) scopedNameSources(m *scopeproof.Colleague, stores []int64) []perstore.NameSource {
	if t.owners.docket.Kind == "IDENTITY" {
		return t.profileNameSources(m, stores)
	}
	if !t.coversCandidates(m, stores) {
		return nil
	}
	return t.nameSources(m)
}

// profileNameSources 按独立分配或直授分组，原单门店和所有实际工作门店都要具备核对权。
func (t *approvalTicket) profileNameSources(m *scopeproof.Colleague, stores []int64) []perstore.NameSource {
	scope := append(slices.Clone(stores), t.owners.docket.OrgID)
	slices.Sort(scope)
	scope = slices.Compact(scope)
	items := personnelItems(t.team.Catalog)
	groups := map[[4]int64]map[int64]scopeproof.Row{}
	for _, row := range m.Rows {
		id, ok := t.profileNameLeaf(m, row, items[row.ItemID])
		if !ok || !slices.Contains(scope, id) {
			continue
		}
		// 同一核准分配、角色、授权面的叶子才能共同组成一份资格。
		k := [4]int64{row.DirectID, row.AssignmentID, row.RoleID, row.GrantID}
		if groups[k] == nil {
			groups[k] = map[int64]scopeproof.Row{}
		}
		groups[k][id] = row
	}
	return completeNameSources(m, groups, scope, items)
}

// profileNameLeaf 按门店目录对象、当日有效窗口和原件用途核对每个叶子。
func (t *approvalTicket) profileNameLeaf(m *scopeproof.Colleague, row scopeproof.Row, item scopecatalog.Item) (int64, bool) {
	if item.Action != "checkName" {
		return 0, false
	}
	req := t.approvalRequest(m, "checkName", "name", "VERIFY")
	req.Flow, req.Date, req.Objects = "review", t.profileDay(), []string{row.ObjectID}
	req.Fields = map[string]string{"name": "read", "identity.number": "read", "identity.photo": "original"}
	// 门店须能由该目录项的实际配置独立解析。
	if !configObjectMatches(req, item, row) {
		return 0, false
	}
	profile, err := scopecatalog.NormalizeProfile(item.Profile)
	if err != nil || profile.Node != req.Node || !approvalAllowed(req, profile, row) {
		return 0, false
	}
	id, err := strconv.ParseInt(row.Key, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == row.Key
}

// completeNameSources 按稳定门店顺序冻结各授权叶子，任一门店撤权都使原来源失效。
func completeNameSources(m *scopeproof.Colleague, groups map[[4]int64]map[int64]scopeproof.Row, scope []int64, items map[string]scopecatalog.Item) []perstore.NameSource {
	var out []perstore.NameSource
	for k, byStore := range groups {
		if len(byStore) != len(scope) {
			continue
		}
		var rows []scopeproof.Row
		for _, id := range scope {
			rows = append(rows, byStore[id])
		}
		source := fmt.Sprintf("direct:%d:grant:%d", k[0], k[3])
		// 单店保持原已签任务的摘要，跨店绑定同一目录配置及全部叶子。
		profile, _ := scopecatalog.NormalizeProfile(items[rows[0].ItemID].Profile)
		digest := orgDigest(workActor(m), rows, profile)
		if len(rows) == 1 {
			digest = orgDigest(workActor(m), rows[0], profile)
		}
		out = append(out, perstore.NameSource{Actor: workActor(m), Source: source, Digest: digest})
	}
	return out
}
