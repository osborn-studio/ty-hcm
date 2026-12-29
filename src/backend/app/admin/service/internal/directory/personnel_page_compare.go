// 审批详情沿用现行待办池、锁序和冻结规则，接收步骤与终审分开投影。
package directory

import (
	"context"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// PageCompare 不接受用途、步骤、门店或人员号。
func (w Workflow) PageCompare(ctx context.Context, in *api.PersonnelCompareQuery) (*api.PersonnelCompareReply, error) {
	if in.GetRequestId() != "" || in.GetResultAction() != "" || in.GetEmploymentNo() != "" {
		return w.editResult(ctx, in)
	}
	id, err := per.RecordID(in.GetCaseId())
	if err != nil || fmt.Sprint(id) != in.CaseId || !compareVersion(in.RevisionNo) || !compareVersion(in.ExpectedVersion) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelCompareReply
	// 读取前重新选账、取企业锁并复核原单。
	err = w.runPERAction(ctx, id, false, func(x *workSession) error {
		t, e := x.oneDateApproval(id)
		if e != nil {
			return e
		}
		out, e = t.comparePurpose(in)
		return e
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// comparePurpose 处置与原单修改分别验权，不能同时指定两个用途。
func (t *approvalTicket) comparePurpose(in *api.PersonnelCompareQuery) (*api.PersonnelCompareReply, error) {
	if !in.Blocked {
		return t.comparePage(in)
	}
	if in.RevisionId != "" {
		return nil, ErrInvalid
	}
	return t.blockedCompare(in)
}

// compareVersion 只收规范十进制文本。
func compareVersion(raw string) bool {
	v, err := per.RecordID(raw)
	return err == nil && fmt.Sprint(v) == raw
}

// compareCurrent 先核当前步骤，再核版本，过期链接不提示当前明细。
func (t *approvalTicket) compareCurrent(in *api.PersonnelCompareQuery) (*api.PersonnelCompareReply, error) {
	if t.Value.State != "PENDING" || t.owners == nil || t.pool == nil {
		return nil, ErrForbidden
	}
	if err := t.selectRule(); err != nil {
		return nil, err
	}
	if !t.canAct("APPROVE") {
		return nil, ErrForbidden
	}
	if in.RevisionNo != fmt.Sprint(t.Value.Number) || in.ExpectedVersion != fmt.Sprint(t.Value.Version) {
		return nil, ErrConflict
	}
	// 接收只查本店四项，不建立终审对象。
	if t.fixed.rule.Nodes[t.Value.Step-1].Action == "receive" {
		return t.compareReception()
	}
	return t.compareFinal()
}

// compareName 人员主档必须属于当前企业和获准办理对象。
func (t *approvalTicket) compareName() (string, error) {
	d := t.owners.docket
	return t.Tx.HcmPerPerson.Query().Where(p.TenantID(d.TenantID), p.ID(valueOf(d.PersonID)), p.PersonKey(d.SubjectKey)).Select(p.FieldDisplayName).String(t.ctx)
}

// compareLabels 只向批量目录提交获权键。
func (t *approvalTicket) compareLabels(day string, keys []data.NameKeys) ([]data.NameKeys, error) {
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return nil, ErrConflict
	}
	return data.LoadPersonnelNames(t.ctx, t.Tx.Client(), data.NameBatch{Tenant: t.Actor.TenantID, Book: t.Actor.BookID, Day: date, Rows: keys})
}

// compareReception 只用接收门店矩阵和既有接收工号判定，不查询原店详情。
func (t *approvalTicket) compareReception() (*api.PersonnelCompareReply, error) {
	if err := t.readReception("receive"); err != nil {
		return nil, err
	}
	target := t.body.Term.Target
	versions, err := perstore.LoadFieldVersions(t.ctx, t.Tx.Client(), t.row.TenantID, []string{target.Company})
	if err != nil {
		return nil, err
	}
	v, ok := versions.Resolve(target.Company, valueOf(t.owners.docket.OtherOrgID))
	if !ok || !receiveFields(v.Matrix) {
		return nil, ErrForbidden
	}
	return t.receptionResult(target.Position)
}

// receptionResult 员工和岗位均返回当前获准名称。
func (t *approvalTicket) receptionResult(position string) (*api.PersonnelCompareReply, error) {
	name, err := t.compareName()
	if err != nil {
		return nil, err
	}
	labels, err := t.compareLabels(t.body.Term.Day, []data.NameKeys{{Position: position}})
	if err != nil {
		return nil, err
	}
	return &api.PersonnelCompareReply{Name: &name, StaffNo: t.receiving.StaffNo, Date: &t.body.Term.Day, Position: &labels[0].Position}, nil
}

// receiveFields 复用接收职责的固定上限。
func receiveFields(m per.FieldMatrix) bool {
	for _, key := range []string{"name", "staffNo", "date", "position"} {
		if !m.Allows("receive", key, false) {
			return false
		}
	}
	return true
}
