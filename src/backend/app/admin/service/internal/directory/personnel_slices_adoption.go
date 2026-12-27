// 工作日重签先核已签原片，再比逐日回执和同日各任职，不生成新交接。
package directory

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// payrollRevision 本次另行核准的任职来源和原日明细对应的受控引用。
type payrollRevision struct {
	month PayrollMonth // 当前任职与责任范围
	proof string       // 对照交接的本次核准依据
}

// reviewDay 仅供同一授权事务在核过原批租约、原键和当前任职依据后调用。
func (c payrollSigning) reviewDay(ctx context.Context, tx *ent.Tx, q data.FollowupRequest, now payrollRevision) (data.PayrollAdoption, error) {
	if err := c.proofs(ctx, tx, true); err != nil {
		return data.PayrollAdoption{}, err
	}
	if c.batch.TenantID != q.Source.TenantID || c.batch.BookID != q.BookID {
		return data.PayrollAdoption{}, roles.ErrConflict
	}
	current, err := now.month.StoredAxes(ctx, tx.Client())
	if err != nil {
		return data.PayrollAdoption{}, err
	}
	// 每片依赖有变化都要另走核准，不能照旧件补发。
	diff, err := c.changedDay(q, current)
	if err != nil {
		return data.PayrollAdoption{}, err
	}
	adopted, err := data.ReviewPayrollDay(ctx, tx, q, now.proof)
	if err != nil {
		return data.PayrollAdoption{}, err
	}
	adopted.Changed = adopted.Changed || diff
	return adopted, nil
}

// changedDay 禁止拼接多份原月，已采用原件只与当前同工作同日内容对照。
func (c payrollSigning) changedDay(q data.FollowupRequest, now PayrollMonth) (bool, error) {
	m, err := c.originalMonth(q.EmploymentID, now)
	if err != nil {
		return false, err
	}
	original, err := m.adoptedSlices(q)
	if err != nil {
		return false, err
	}
	current, err := now.adoptedSlices(q)
	if err != nil {
		return false, err
	}
	return !slices.Equal(original, current), nil
}

// originalMonth 必须唯一命中已采用的核算月和真实工作。
func (c payrollSigning) originalMonth(job int64, now PayrollMonth) (PayrollMonth, error) {
	var original PayrollMonth
	for _, m := range c.months {
		if m.Job != job {
			continue
		}
		if original.Job != 0 || m.Month != now.Month || m.Employment != now.Employment {
			return PayrollMonth{}, roles.ErrConflict
		}
		original = m
	}
	if original.Job <= 0 {
		return PayrollMonth{}, roles.ErrConflict
	}
	return original, nil
}

// adoptedSlices 日期所在主岗、兼岗和支援的摘要全部参与核对，顺序不参与判断。
func (p PayrollMonth) adoptedSlices(q data.FollowupRequest) ([]string, error) {
	if p.Zone != q.Zone || p.Tenant != q.Source.TenantID || p.Job != q.EmploymentID || p.Book != q.BookID {
		return nil, roles.ErrConflict
	}
	rows, err := p.Preview()
	if err != nil {
		return nil, err
	}
	var marks []string
	// 主核算在其他账套的日期不在此签发。
	for _, r := range rows {
		if r.Period.From <= q.Period.From && r.Period.Until >= q.Period.Until {
			marks = append(marks, r.Digest)
		}
	}
	if len(marks) == 0 {
		return nil, roles.ErrConflict
	}
	slices.Sort(marks)
	return marks, nil
}
