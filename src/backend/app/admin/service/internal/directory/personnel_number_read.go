// 申请阶段按公司号额展示结论。预览和待入职列表都不返回占位工号。
package directory

import (
	"encoding/json"
	"errors"
	"go-wind-admin/app/admin/service/internal/data/ent"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
	"time"
)

// numberFinding 只在送审时查询。预览和确认并不分配具体号码。
func (t *approvalTicket) numberFinding() error {
	if t.docketBasis == nil || !t.needsNumber() {
		return nil
	}
	q := t.numberReference("")
	t.docketBasis.Number = "工号待核实"
	if t.day.IsZero() {
		return ErrConflict
	}
	q.Lookup.Start = t.day.Format(time.DateOnly)
	// 旧号已核实即可沿用，不以新号队列是否已满判断。
	_, err := t.prepareStaffOrder(q)
	if err == nil {
		t.docketBasis.Number, err = q.PreviewNumber(t.ctx, t.Tx)
	}
	if err != nil && pendingNumberError(err) {
		t.docketBasis.Number = "工号待核实"
		return nil
	}
	return err
}

// pendingNumberError 无权查看的历史与归属冲突均不披露明细。数据库异常向上返回。
func pendingNumberError(err error) bool {
	return errors.Is(err, ErrConflict) || errors.Is(err, ErrForbidden) || errors.Is(err, orgfacts.ErrConflict) || errors.Is(err, orgfacts.ErrMissing) ||
		errors.Is(err, orgfacts.ErrInvalid) || errors.Is(err, orgfacts.ErrForbidden) || errors.Is(err, perstore.ErrSeriesChanged) ||
		errors.Is(err, perstore.ErrSeriesMissing) || errors.Is(err, perstore.ErrSeriesPolicy) || errors.Is(err, perstore.ErrStaffOwnerMissing)
}

// previewNumber 收件人的视图仍走单独的限定投影，不因审批获得待办以外的号码。
func (t *approvalTicket) previewNumber() *string {
	if !t.needsNumber() {
		return t.body.Data.StaffNo
	}
	if t.docketBasis != nil && t.docketBasis.Number != "" {
		return &t.docketBasis.Number
	}
	return nil
}

// pendingNumbers 按已授权门店的修订批量读取留额状态。
func (x *rosterSession) pendingNumbers(ids []int64) (map[int64]string, error) {
	rows, err := x.Tx.HcmPerNumberHold.Query().Where(h.TenantID(x.access.q.Tenant), h.RevisionIDIn(ids...), h.EndedAtIsNil()).All(x.ctx)
	if err != nil {
		return nil, err
	}
	labels := map[int64]string{}
	for _, row := range rows {
		labels[row.RevisionID] = "工号待核"
		if row.State == "RESERVED" {
			labels[row.RevisionID] = "已预留工号名额"
		}
	}
	return labels, nil
}

// pendingStaff 仅允许历史来源按旧单回查。登记单缺少真实留额时只认原核准的沿用决定。
func pendingStaff(r *ent.HcmRevision, legacy, label string) string {
	if label != "" {
		return label
	}
	var snapshot struct {
		Docket *docketSnapshot `json:"docket"` // 只有已经登记的业务使用系统发号
	}
	if json.Unmarshal(r.Snapshot, &snapshot) != nil {
		return ""
	}
	if snapshot.Docket == nil {
		return legacy
	}
	if snapshot.Docket.Number == "沿用原工号" {
		return snapshot.Docket.Number
	}
	return "工号待核"
}
