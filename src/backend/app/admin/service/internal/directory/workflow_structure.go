// 组织改隶、合并与停用始终走独立流程，禁止隐式改名、换负责人或跨品牌承接。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"google.golang.org/protobuf/proto"
	"slices"
)

// structural 仅允许原组织版本支持的结构变更。
func structural(action string) bool {
	return action == "MERGE" || action == "DISABLE" || action == "MOVE"
}

// closeDraft 由服务器冻结原组织与承接目标，不接受浏览器提供的原名称和账号。
func (t *ticket) closeDraft(f *api.WorkForm) error {
	if f.GuardVersion != t.Guard {
		return ErrConflict
	}
	if len(f.Fields) > 0 || f.ClearLeader || f.Organization.OrgId != t.Scope {
		return ErrInvalid
	}
	f = proto.CloneOf(f)
	if err := t.history.structure(f.Organization); err != nil {
		return err
	}
	if !t.validDraft(f.Organization) {
		return ErrInvalid
	}
	if err := t.acceptForm(f); err != nil {
		return err
	}
	return t.freezeOriginal(f.Organization)
}

// structure 按原号补全不可编辑的字段，结构变更不允许同时改负责人。
func (h orgHistory) structure(a *api.OrgApproval) error {
	if a.OrgId == 0 || a.OrgId == h.root || a.LeaderId != 0 || a.Kind != "" || a.Name != "" || a.Code != "" || a.EffectiveOn < h.today {
		return ErrInvalid
	}
	if (a.Action == "MERGE") != (a.MergeId != 0) || a.Action != "MOVE" && (a.ParentId != 0 || a.Brand != "") {
		return ErrInvalid
	}
	view, err := orgperiod.At(h.rows, h.root, a.EffectiveOn)
	n := view[a.OrgId]
	if err != nil || n.Status != "ON" || n.Until != "" || n.From >= a.EffectiveOn {
		return ErrConflict
	}
	if !validDestination(a, n, view) {
		return ErrConflict
	}
	if a.Action != "MOVE" {
		a.ParentId, a.Brand = n.ParentID, n.Brand
	}
	a.Name, a.Code, a.Kind, a.LeaderId = n.Name, n.Code, n.Kind, n.LeaderID
	return nil
}

// validDestination 合并承接须同类同品牌且有效。改隶须明示匹配目标的品牌或保留原值。
func validDestination(a *api.OrgApproval, n orgperiod.Node, nodes map[uint32]orgperiod.Node) bool {
	if a.Action == "DISABLE" {
		return true
	}
	id := a.MergeId
	if a.Action == "MOVE" {
		id = a.ParentId
	}
	dst := nodes[id]
	path, err := orgperiod.Path(nodes, id)
	if err != nil || slices.Contains(path, n.ID) || dst.Status != "ON" || dst.Until != "" {
		return false
	}
	if a.Action == "MERGE" {
		return n.Kind == dst.Kind && n.Brand == dst.Brand
	}
	return a.ParentId != n.ParentID && (a.Brand == n.Brand || a.Brand == dst.Brand)
}
