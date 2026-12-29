// 经办选择与配置分开。原单只保留核验后的业务值和密封原因引用。
package directory

import (
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// moveSelection 与 Term.Target 共同表示原单选择，不保存明文原因。
type moveSelection struct {
	Promotion  bool   `json:",omitempty"` // 晋升换岗仍走调岗审批
	Department string // 经办选择的实际部门
	Kind       string // 本公司或跨公司
	PayrollKey string // 经办主动限定的工资组合，自动择组时为空
	Incomplete bool   // 首稿等待系统配置，提交前须补全核对
}

// validGrade 只变职级不允许夹带换岗字段。晋升同时换岗按 TRANSFER 核对。
func validGrade(d *api.PersonnelMoveTarget) bool {
	return d != nil && per.TermReference(d.Grade) && d.Company == "" && d.ObjectId == "" && d.DepartmentId == "" && d.Position == "" &&
		d.Relation == "" && d.PayGroup == "" && d.Occupy == nil && d.ExemptReason == "" && d.TransferType == ""
}

// validDirectAxis 只允许转正、职级这两种直接改变单独属性的意图。
func (v *termChange) validDirectAxis() bool {
	p := v.proof
	return p.Axis == "STATUS" && p.Value == "REGULAR" || p.Axis == "GRADE" && per.TermReference(p.Value)
}

// validTransferChoice 明确区分未选和免占。公司与实际工作归属在锁内比较。
func validTransferChoice(d *api.PersonnelMoveTarget) bool {
	if d == nil || d.Grade != "" || d.Occupy == nil || d.GetOccupy() && d.ExemptReason != "" {
		return false
	}
	dep, err := per.PlatformID(d.DepartmentId)
	if err != nil || fmt.Sprint(dep) != d.DepartmentId || d.TransferType != "INTERNAL" && d.TransferType != "CROSS_COMPANY" {
		return false
	}
	for _, k := range []string{d.Company, d.ObjectId, d.Position, d.Relation, d.PayGroup} {
		if !per.TermReference(k) {
			return false
		}
	}
	return true
}

// prepareChoice 原公司由锁定的工作确定，免占原因密封后才允许写入原件。
func (t *approvalTicket) prepareChoice(j *ent.HcmPerEmployment, s *api.PersonnelMoveTarget) error {
	if t.body.Selection == nil {
		return nil
	}
	d := t.body.Term.Target
	if d.Store == "" || (s.TransferType == "INTERNAL") != (d.Company == j.EmployerKey) {
		return roles.ErrConflict
	}
	if !t.permit(t.me, "entry", "submit", "DRAFT") {
		return ErrForbidden
	}
	return t.sealChoiceReason(j, s.ExemptReason)
}

// sealChoiceReason 免占必须为劳务并独立提交本次原因。
func (t *approvalTicket) sealChoiceReason(j *ent.HcmPerEmployment, reason string) error {
	d := t.body.Term.Target
	if !d.SeatExempt {
		return nil
	}
	if d.Relation != "LABOR" || !orgText(reason) {
		return roles.ErrConflict
	}
	// 始终由服务端生成引用，禁止指定已有的原因号。
	id, err := perstore.SealExemptReason(t.ctx, t.Tx, j, reason)
	if err == nil {
		d.ExemptRef = &id
	}
	return err
}

// receivingSeat 新办沿用原主职份额，额度来自核准岗位，实际占位交给公共编制服务。
func (x *transferChange) receivingSeat() (perstore.SeatProof, error) {
	if x.body.Selection == nil {
		return x.q.TransferSeat(x.ctx, x.Tx.Client(), x.proof)
	}
	d, s := x.proof.Target, x.segment
	reserve := !d.SeatExempt
	return perstore.SeatProof{Book: x.proof.Book, Company: d.Company, Store: d.Store, Source: x.q.Key, Version: x.body.Version, Segment: d.Segment,
		Arrival: x.proof.Day, Quota: d.Quota, Share: s.ShareKey, Amount: s.Fte, Reserve: &reserve}, nil
}

// sealMoveInput 选择免占与提交新金额共用本次办理事务，后续任一步失败均回滚。
func (t *approvalTicket) sealMoveInput(job *ent.HcmPerEmployment, in *api.PersonnelMoveRequest) error {
	if err := t.prepareChoice(job, in.Target); err != nil {
		return err
	}
	if t.changesAmount() {
		return t.sealMoveSalary(job, in.GetAmount())
	}
	return nil
}

// moveOriginAllowed 未读工作前仅确认原店动作资格。原公司由工作锁定后两侧再次一起授权。
func (t *approvalTicket) moveOriginAllowed() bool {
	initial := *t
	p := *t.body.Term
	p.Target = nil
	initial.body.Term = &p
	return initial.permit(t.me, "entry", "submit", "DRAFT")
}
