package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"slices"
	"strconv"
	"strings"
)

// loadTree 组织基线只读取 Holo 当期原树。无业务目录的管理人仍可进入空工作台。
func (x *workSession) loadTree() error {
	for _, item := range x.team.Catalog.Items {
		if item.Resource != "organization" {
			continue
		}
		source, err := readOrgSource(x.Actor.TenantID)
		if err != nil {
			return err
		}
		if source == nil || source.BookID != x.Actor.BookID {
			return nil
		}
		x.history = orgHistory{Editor: x.Editor}
		return x.history.load(x.ctx, source.RootID)
	}
	return nil
}

// scopes 只允许按新增的父组织或待改隶的门店配置流程。
func (x *workSession) scopes() []*api.WorkChoice {
	h := x.history
	if h.root == 0 {
		return nil
	}
	view, err := orgperiod.At(h.rows, h.root, h.today)
	if err != nil {
		return nil
	}
	return x.pickScopes(view)
}

// workScope 不信任目录同名项或其他企业的同编号节点。
func workScope(o scopecatalog.Object, n orgperiod.Node) bool {
	if n.ID == 0 || n.Status != "ON" || o.Group != "" || o.Key != fmt.Sprint(n.ID) {
		return false
	}
	switch n.Kind {
	case "GROUP", "STORE", "DEPARTMENT":
		return o.Kind == n.Kind
	case "BRAND", "SINGLE", "COMPANY":
		return o.Kind == "COMPANY"
	}
	return false
}

// choice 核对单据与核准范围一一对应。
func (x *workSession) choice(business, id string) *api.WorkChoice {
	var pick *api.WorkChoice
	for _, s := range x.scopes() {
		if s.Business == business && s.Id == id {
			if pick != nil {
				return nil
			}
			pick = s
		}
	}
	return pick
}

// Rules 仅完整管理员可获取目标清单。
func (w Workflow) Rules(ctx context.Context, _ *api.Empty) (*api.WorkRules, error) {
	out := &api.WorkRules{}
	err := w.run(ctx, true, false, func(x *workSession) error {
		out.Guard = x.Guard
		out.Scopes = x.scopes()
		for _, r := range x.rules {
			out.Rules = append(out.Rules, r.view())
		}
		out.People, out.Roles = x.targets()
		return nil
	})
	return out, err
}

// targets 按当前企业稳定键去重，正式角色与直授严格区分。
func (x *workSession) targets() ([]*api.WorkChoice, []*api.WorkChoice) {
	var people, roles []*api.WorkChoice
	seen := map[string]bool{}
	for _, m := range x.team.Members {
		if !seen[m.Person] {
			people = append(people, &api.WorkChoice{Id: m.Person, Name: m.Name})
			seen[m.Person] = true
		}
	}
	for id, name := range x.team.Roles {
		roles = append(roles, &api.WorkChoice{Id: fmt.Sprint(id), Name: name})
	}
	order := func(a, b *api.WorkChoice) int { return strings.Compare(a.Id, b.Id) }
	slices.SortFunc(people, order)
	slices.SortFunc(roles, order)
	return people, roles
}

// pickScopes 只返回目录和生效树同时存在的节点。
func (x *workSession) pickScopes(view map[uint32]orgperiod.Node) []*api.WorkChoice {
	var choices []*api.WorkChoice
	for _, item := range x.team.Catalog.Items {
		if item.Resource != "organization" || !slices.Contains([]string{"create", "update", "move", "merge", "disable"}, item.Action) {
			continue
		}
		for _, o := range item.Objects {
			id, _ := strconv.ParseUint(o.Key, 10, 32)
			n := view[uint32(id)]
			if !workScope(o, n) || structural(strings.ToUpper(item.Action)) && n.ID == x.history.root {
				continue
			}
			choices = append(choices, &api.WorkChoice{Id: o.ID, Name: n.Name, Business: strings.ToUpper(item.Action), OrgId: n.ID, Kind: n.Kind, Code: n.Code, Brand: n.Brand})
		}
	}
	return choices
}
