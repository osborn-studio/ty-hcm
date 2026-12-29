// 在职人员的历史用工安排与当前任职段采用同一核准来源。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// sealOpeningReason 采用后按本人和公司独立保留说明，原工作簿到期不影响任职依据。
func (x *openingSession) sealOpeningReason(person int64, job *per.SeatNeed) error {
	t := x.row.IssueTerms()
	if !t.ValidCapacity() || t.Capacity != "EXEMPT" || !job.Labor {
		return roles.ErrConflict
	}
	use := data.SecretUse{Tenant: x.lookup.Tenant, Book: x.lookup.Book, Command: x.command.ID, Case: x.rev.CaseID, Person: person, Company: x.post.EmployerKey, Subject: x.frozen.Subject, Scope: "opening-exempt:" + job.Job}
	body := []byte(t.Reason)
	defer clear(body)
	ref, err := x.vault.Write(x.ctx, x.Tx, data.SecretWrite{Use: use, Item: "EXEMPT_REASON", Plain: body})
	if err == nil {
		job.Reason = fmt.Sprint(ref.ID)
	}
	return err
}

// openingTerms 核准部门和当前试用提醒随任职一起写入，免占仅传引用。
func (x *openingSession) openingTerms(r *perstore.OnboardRows, row perstore.OpeningRow) error {
	r.DepartmentID = &x.post.DepartmentID
	if row.Job.Exempt {
		ref, err := per.RecordID(row.Job.Reason)
		if err != nil {
			return err
		}
		r.ExemptRef = &ref
	}
	// 启用日前已过试用的人员无需生成新提醒。
	if row.TrialEnd >= row.Enabled {
		last, err := time.Parse(time.DateOnly, row.TrialEnd)
		if err != nil {
			return err
		}
		next := last.AddDate(0, 0, 1)
		r.Status, r.PlannedUntil = "PROBATION", &next
	}
	return nil
}
