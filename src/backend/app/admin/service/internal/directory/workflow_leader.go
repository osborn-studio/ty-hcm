// 工作流只借用发起人实际获权的 Holo 用户查询，审批权限不等于用户目录权限。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	wire "go-wind-admin/api/gen/go/identity/service/v1"
	"slices"
)

// leaderCheck 在保存、提交和派发分别确认当前有效账号、目录权限和本人身份。
func (t *ticket) leaderCheck(f *api.WorkForm) error {
	a := f.Organization
	if !slices.Contains(f.Fields, "leaderId") && (a.Action != "CREATE" || a.LeaderId == 0) {
		return nil
	}
	if t.Value.Owner != workActor(t.me) {
		return ErrForbidden
	}
	codes, err := Codes(t.ctx, t.Tx.Client(), t.subject)
	if err != nil {
		return err
	}
	op := Operation{Codes: codes, TenantID: t.Actor.TenantID, ID: a.OrgId, Mask: f.Fields}
	if err = orgLeader(t.ctx, t.Tx, &op, &wire.DirectoryItem{LeaderId: a.LeaderId}); err != nil {
		return err
	}
	t.leaderCodes = codes
	return nil
}
