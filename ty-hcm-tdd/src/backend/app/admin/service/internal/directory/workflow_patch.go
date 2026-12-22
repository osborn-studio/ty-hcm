// 申请人修改已有组织时只能提交显式差异。审批和执行沿用首次受理的原版本。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"google.golang.org/protobuf/proto"
)

// fillPatch 冻结原节点，防止审批期间的更名或负责人调整被后提交覆盖。
func (t *ticket) fillPatch(f *api.WorkForm) error {
	if f.GuardVersion != t.Guard {
		return ErrConflict
	}
	f = proto.CloneOf(f)
	a := f.Organization
	if a.OrgId != t.Scope || a.Action != "UPDATE" || a.EffectiveOn < t.history.today {
		return ErrInvalid
	}
	if err := t.history.patch(a, f.Fields, f.ClearLeader); err != nil {
		return err
	}
	if !t.validDraft(a) {
		return ErrInvalid
	}
	if err := t.acceptForm(f); err != nil {
		return err
	}
	return t.freezeOriginal(a)
}

// freezeOriginal 只冻结目标节点，避免其他无关变更阻断申请。
func (t *ticket) freezeOriginal(a *api.OrgApproval) error {
	n, err := orgperiod.At(t.history.rows, t.history.root, a.EffectiveOn)
	if err != nil {
		return ErrConflict
	}
	t.Original = orgDigest(n[t.Scope])
	return nil
}

// stillOriginal 核对单据提交、审批完成后执行时的真实快照。
func (t *ticket) stillOriginal(n orgperiod.Node) bool {
	if t.Form.Business != "UPDATE" && (!structural(t.Form.Business) || t.Form.GuardVersion == 0) {
		return true
	}
	return t.Original != "" && t.Original == orgDigest(n)
}
