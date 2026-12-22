// 树、授权候选和职责统计一律使用同一业务日。
package directory

import (
	"errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	identity "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/orgcompare"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"maps"
	"slices"
	"strings"
	"time"
)

// tree 没有历史资料时保留原目录，查询越过已核准边界明确返回缺失。
func (h *orgHistory) tree(day string) (*api.OrgTree, error) {
	if day == "" {
		day = h.today
	}
	if _, err := orgclock.Start(day, h.zone); err != nil {
		return nil, ErrInvalid
	}
	out := &api.OrgTree{Day: day, Today: h.today, TimeZone: h.zone, GuardVersion: h.Guard, Managed: len(h.rows) > 0}
	if !out.Managed {
		return out, nil
	}
	view, err := orgperiod.At(h.rows, h.root, day)
	if errors.Is(err, orgperiod.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, ErrConflict
	}
	return out, h.fillTree(out, view)
}

// fillTree 当天才能看到办理按钮，旧日只提供授权回读。
func (h *orgHistory) fillTree(out *api.OrgTree, view map[uint32]orgperiod.Node) error {
	if out.Day == h.today {
		out.Approvals = h.approvals
	}
	for _, id := range slices.Sorted(maps.Keys(view)) {
		n := view[id]
		out.Items = append(out.Items, &api.OrgSnapshot{Node: orgItemAt(n), Kind: n.Kind, Brand: n.Brand, From: n.From, Until: n.Until, MergeId: n.MergeID, Revision: n.Version, PathName: orgNames(view, id)})
	}
	out.Facts = h.facts(out)
	return h.compare(out)
}

// orgItemAt 禁止把当前联系人、法人或负责人资料带入历史日。
func orgItemAt(n orgperiod.Node) *identity.DirectoryItem {
	return &identity.DirectoryItem{Id: n.ID, ParentId: n.ParentID, LeaderId: n.LeaderID, Type: orgactivation.Type(n.Kind), Name: n.Name, Code: n.Code, Status: n.Status}
}

// orgNames 只对已校验的当日完整父链生成显示路径。
func orgNames(view map[uint32]orgperiod.Node, id uint32) string {
	keys, _ := orgperiod.Path(view, id)
	names := make([]string, len(keys))
	for i, k := range keys {
		names[i] = view[k].Name
	}
	return strings.Join(names, " / ")
}

// compare 只有受控输入明确提供旧清册才出差异，不能将缺失视作空表。
func (h *orgHistory) compare(out *api.OrgTree) error {
	if h.source == nil || h.source.Previous == nil || out.Day != h.today {
		return nil
	}
	now := []orgcompare.Candidate{}
	for _, r := range out.Items {
		if r.Kind == "STORE" && r.Node.Status == "ON" {
			now = append(now, orgcompare.Candidate{ID: r.Node.Id, Code: r.Node.Code, Name: r.Node.Name, Path: r.PathName})
		}
	}
	// 旧候选与当日有效门店按稳定编号逐项核对。
	diffs, err := orgcompare.Compare(h.source.Previous, now)
	if err != nil {
		return ErrConflict
	}
	for _, d := range diffs {
		out.Differences = append(out.Differences, &api.OrgDifference{OrgId: d.ID, Kind: d.Kind, Before: candidateLabel(d.Before), After: candidateLabel(d.After)})
	}
	return nil
}

// candidateLabel 编码、名称和路径中的任一变化均需可见。
func candidateLabel(v orgcompare.Candidate) string {
	if v.ID == 0 {
		return ""
	}
	return v.Code + " · " + v.Name + " · " + v.Path
}

// facts 组织管理员不默认获得核算汇总，额外核准后按可见节点核对。
func (h *orgHistory) facts(out *api.OrgTree) *api.OrgFacts {
	missing := &api.OrgFacts{Pending: true, Issue: "MISSING"}
	if h.key == "" || h.source == nil || !slices.Contains(h.source.FactReaders, h.key) {
		return missing
	}
	end := orgDate(out.Day).AddDate(0, 0, 1).Format(time.DateOnly)
	scope := orgfacts.Scope{TenantID: h.Actor.TenantID, BookID: h.Actor.BookID, Period: orgfacts.Period{From: out.Day, Until: end}}
	for _, r := range out.Items {
		if r.Node.Status == "ON" {
			scope.OrgIDs = append(scope.OrgIDs, r.Node.Id)
		}
	}
	// 来源存在冲突时整份标为待处理，不返回局部统计。
	data, err := orgfacts.Evaluate(scope, h.source.Facts)
	if err != nil {
		return &api.OrgFacts{Pending: true, Issue: "CONFLICT"}
	}
	return reportView(data)
}

// reportView 只展示统计和核准主体，不回传自然人及审批材料。
func reportView(data orgfacts.Report) *api.OrgFacts {
	result := &api.OrgFacts{People: int32(data.People), Employments: int32(data.Employments), Segments: int32(data.Segments), Costs: int32(data.Costs), Postings: int32(data.Postings), Pending: data.Pending}
	if data.Pending {
		result.Issue = "MISSING"
	}
	for _, p := range data.Parties {
		result.Parties = append(result.Parties, &api.OrgParty{OrgId: p.OrgID, Duty: p.Duty, Party: p.Party, From: p.From, Until: p.Until, Revision: p.Revision})
	}
	return result
}
