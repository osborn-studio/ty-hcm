// 角色修订和业务鉴权共享严格的字段、状态与流程条件核对。
package scopelimit

import (
	"encoding/json"
	"reflect"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// withProfile 从本次核准事项构造数据库四列。旧无状态事项仍写空对象和 STATELESS。
func (in Input) withProfile(row *ent.HcmGrantCreate) (*ent.HcmGrantCreate, error) {
	p, err := scopecatalog.NormalizeProfile(in.Profile)
	if err != nil {
		return nil, roles.ErrInvalid
	}
	fields, err := json.Marshal(p.Fields)
	if err != nil {
		return nil, err
	}
	states, err := json.Marshal(p.States)
	if err != nil {
		return nil, err
	}
	// 没有审批动作时保留数据库空值，拒绝用空串代替流程节点。
	if p.Flow != "" {
		row.SetFlowAction(p.Flow).SetNodeCode(p.Node)
	}
	return row.SetFieldPolicy(fields).SetStateSet(states), nil
}

// MatchesProfile 只核对四列业务条件，调用方另行核对菜单、动作、对象、来源与效力。
func MatchesProfile(g *ent.HcmGrant, expected *scopecatalog.Profile) bool {
	want, err := scopecatalog.NormalizeProfile(expected)
	if err != nil || g == nil {
		return false
	}
	// 结构损坏、附加字段用途或缺少状态时不能退回到默认允许。
	actual, ok := readProfile(g)
	if !ok {
		return false
	}
	got, err := scopecatalog.NormalizeProfile(&actual)
	return err == nil && reflect.DeepEqual(want, got)
}

// readProfile 库中两份 JSON 都要有效，节点和流程动作必须同时为空或都有值。
func readProfile(g *ent.HcmGrant) (scopecatalog.Profile, bool) {
	var p scopecatalog.Profile
	if !scopecatalog.ValidDocument(g.FieldPolicy) || !scopecatalog.ValidDocument(g.StateSet) {
		return p, false
	}
	if json.Unmarshal(g.FieldPolicy, &p.Fields) != nil || p.Fields == nil || json.Unmarshal(g.StateSet, &p.States) != nil {
		return p, false
	}
	if g.FlowAction == nil && g.NodeCode == nil {
		return p, true
	}
	if g.FlowAction == nil || g.NodeCode == nil || *g.FlowAction == "" || *g.NodeCode == "" {
		return p, false
	}
	p.Flow, p.Node = *g.FlowAction, *g.NodeCode
	return p, true
}
