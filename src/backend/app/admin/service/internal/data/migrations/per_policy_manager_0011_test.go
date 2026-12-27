// 上级由签认名册及每日实际任职决定。不得用一个登录账号代替人、工作和段的冻结引用。
package migrations

import (
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/perstore"
)

// managers11 两个稳定岗位使用同一核准组织版，子岗位明确反向引用上级岗位。
func (o office11) managers11(t *testing.T) (int64, int64) {
	t.Helper()
	v := o.post11(t)
	a := o.draft11(t, v)
	checkOK(t, o.decide11(t, 2, a))
	mustExec(t, o.db, `INSERT INTO sys_positions(id,tenant_id,name,code,status,org_unit_id) VALUES(13,1,'乙','P13','ON',12)`)
	v.Key = "post-13"
	v.Spec = []byte(strings.NewReplacer("P12", "P13", "Q12", "Q13", `"positionId":12`, `"positionId":13,"reportsTo":"P12"`).Replace(string(v.Spec)))
	// 岗位原号与政策原号分别回查。
	b := o.draft11(t, v)
	checkOK(t, o.decide11(t, 2, b))
	var parent, child int64
	checkOK(t, o.db.QueryRow(`SELECT max(id) FILTER(WHERE policy_id=$1),max(id) FILTER(WHERE policy_id=$2) FROM hcm_per_post_version`, a.ID, b.ID).Scan(&parent, &child))
	return parent, child
}

// managerJob11 雇佣和主职同时生效。第二名上级在后一天到岗。
func (o office11) managerJob11(t *testing.T, first bool) {
	t.Helper()
	if first {
		seedPERPeople(t, o.db)
		mustExec(t, o.db, "BEGIN;"+perInsertEmployment+`(31,1,1,1,'E1',11,'E1','LABOR','R1',1,'2028-02-01','2028-03-01');`+
			perInsertSegment+`(41,1,1,1,'S1',31,'PRIMARY',12,'W12','UTC','P12','A','1','Q12','O1','G1','C1','CNY','R1','2028-02-01','2028-03-01');COMMIT`)
		return
	}
	// 第二人也是真实有效的工作，不能因同一岗位只取第一条。
	mustExec(t, o.db, "BEGIN;"+perInsertEmployment+`(32,1,1,1,'E2',12,'E1','LABOR','R2',1,'2028-02-02','2028-03-01');`+
		perInsertSegment+`(42,1,1,1,'S2',32,'PRIMARY',12,'W12','UTC','P12','A','1','Q12','O2','G1','C1','CNY','R2','2028-02-02','2028-03-01');COMMIT`)
}

// TestPER0011Managers 空岗不猜，唯一自动，多名须选。跨期、拼错原号、自选本人均阻断。
func TestPER0011Managers(t *testing.T) {
	o := setup11(t)
	parent, child := o.managers11(t)
	q := perstore.Lookup{Tenant: 1, Book: 1, Store: "12", Day: time.Date(2028, 2, 2, 0, 0, 0, 0, time.UTC)}
	req := perstore.SupervisorRequest{Post: child, Units: []int64{12}}
	o.supervisor11(t, q, req, 0)
	o.managerJob11(t, true)
	o.supervisor11(t, q, req, 11)
	o.managerJob11(t, false)
	o.supervisor11(t, q, req, 0)
	// 人工选择也必须完整绑定到当日生效的四个原号。
	req.Choice = perstore.Supervisor{Person: 12, Employment: 32, Segment: 42, Post: parent}
	o.supervisor11(t, q, req, 12)
	o.invalidManager11(t, q, req)
}

// invalidManager11 每轮只改一个事实。
func (o office11) invalidManager11(t *testing.T, q perstore.Lookup, req perstore.SupervisorRequest) {
	t.Helper()
	bad := req
	bad.Subject = 12
	o.supervisor11(t, q, bad, 0)
	bad = req
	bad.Choice.Segment = 41
	o.supervisor11(t, q, bad, 0)
	bad = req
	bad.Units = []int64{11}
	o.supervisor11(t, q, bad, 0)
	q.Day = q.Day.AddDate(0, 0, -1)
	o.supervisor11(t, q, req, 0)
}

// supervisor11 失败不得带出候选人。
func (o office11) supervisor11(t *testing.T, q perstore.Lookup, r perstore.SupervisorRequest, want int64) {
	t.Helper()
	got, err := q.SupervisorAt(o.ctx, o.client, r)
	if got.Person != want || (err == nil) != (want != 0) {
		t.Fatalf("上级应为 %d，返回 %v，错误 %v", want, got, err)
	}
}
