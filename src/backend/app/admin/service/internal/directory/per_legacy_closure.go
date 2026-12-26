// 隔离旧稿的旁路。兼容期只回查合法的旧确认，不能重建单据或打开旧稿上传。
package directory

import (
	"context"
	"errors"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ErrLegacyDisabled 仅在原权限已验证后返回。
var ErrLegacyDisabled = errors.New("旧入口已停用")

// LegacyUploadAccess 仅核旧授权和原稿归属，禁止落临时文件。
func (a SelfAccess) LegacyUploadAccess(ctx context.Context, q *api.PersonnelDraftRequest) error {
	_, err := a.entryOperation(ctx, "CHECK", q, &entryFiles{})
	return err
}

// LegacyImportReceipt 旧模板只读已完成的同号确认，不调用导入预检或确认的写入步骤。
func (a SelfAccess) LegacyImportReceipt(ctx context.Context, q *api.PersonnelImportConfirmRequest) (*api.PersonnelImportGroupsReply, error) {
	if q.Batch == nil || !validKey(q.CommandId) {
		return nil, roles.ErrInvalid
	}
	r := &applyRun{in: q, importRun: importRun{id: q.Batch.ObjectId, request: q.Batch.RequestId}}
	err := a.fileWork(ctx, r.id, false, func(x *importSession) error {
		b, err := x.applyBatch(q.Batch)
		if err != nil {
			return err
		}
		return r.identify(x, b)
	})
	if err != nil {
		return nil, err
	}
	if !r.done {
		return nil, ErrLegacyDisabled
	}
	return a.ImportGroups(ctx, q.Batch)
}

// LegacyApprovalAccess 禁止用旧提交、重送、重新指派或重开代替新流程，先核原动作权限。
func (w Workflow) LegacyApprovalAccess(ctx context.Context, q *api.PersonnelApprovalAction, write bool) error {
	id, err := per.RecordID(q.GetCaseId())
	if err != nil || !legacyNumber(q.CaseId) {
		return ErrInvalid
	}
	return w.legacyWork(ctx, false, func(x *workSession) error {
		if q.ExecutionVersion != "" {
			if !executionAction(q, write) {
				return ErrInvalid
			}
			exec, err := x.executionTicket(id)
			if err != nil {
				return err
			}
			if !exec.entryOperator(q.Action) {
				return ErrForbidden
			}
			return nil
		}
		if !validApproval(q, write) {
			return ErrInvalid
		}
		return x.legacyActor(id, q.Action)
	})
}

// legacyActor 原绑定和独立授权须在旧原单上同时成立。未送审的原稿无需重新选规则。
func (x *workSession) legacyActor(id int64, action string) error {
	rows, err := x.approvalTickets(id)
	if err != nil {
		return err
	}
	if len(rows) != 1 {
		return roles.ErrNotFound
	}
	t := rows[0]
	if x.me == nil || x.entryStore(t.body.Object) != t.body.Store {
		return ErrForbidden
	}
	if t.row.FlowRuleID != nil {
		if err = t.selectRule(); err != nil {
			return err
		}
	}
	if !t.canAct(action) {
		return ErrForbidden
	}
	return nil
}
