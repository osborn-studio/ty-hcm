// 调店与跨雇主判定仅使用合成雇佣行，不访问数据库或修改输入。
package perstore

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// transferJobsRequest 返回一项合法跨雇主转移请求。
func transferJobsRequest() TransferJobs {
	return TransferJobs{Tenant: 1, Person: 2, Job: 3, From: "FROM", To: "TO", Day: "2026-12-21"}
}

// transferJobsSource 返回生效日前开始的开放原雇佣。
func transferJobsSource() *ent.HcmPerEmployment {
	return &ent.HcmPerEmployment{
		ID: 3, TenantID: 1, PersonID: 2, EmployerKey: "FROM",
		ValidFrom: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	}
}

// TestPERTransferJobsSameEmployer 验证同雇主调动只要求原雇佣合法。
func TestPERTransferJobsSameEmployer(t *testing.T) {
	q := transferJobsRequest()
	q.To = q.From
	if err := q.Check([]*ent.HcmPerEmployment{transferJobsSource()}); err != nil {
		t.Fatalf("合法同雇主调动应通过，实际 %v", err)
	}
}

// transferJobsRequestCase 描述对合法请求的一项改动。
type transferJobsRequestCase struct {
	name   string              // 场景名称
	change func(*TransferJobs) // 请求改动
}

// transferJobsInvalidRequests 提供非法标识、雇主键和严格日期输入。
func transferJobsInvalidRequests() []transferJobsRequestCase {
	return []transferJobsRequestCase{
		{"企业为零", func(q *TransferJobs) { q.Tenant = 0 }},
		{"人员为负", func(q *TransferJobs) { q.Person = -1 }},
		{"雇佣为零", func(q *TransferJobs) { q.Job = 0 }},
		{"原雇主为空", func(q *TransferJobs) { q.From = "" }},
		{"接收雇主含空白", func(q *TransferJobs) { q.To = " TO " }},
		{"日期为空", func(q *TransferJobs) { q.Day = "" }},
		{"日期未补零", func(q *TransferJobs) { q.Day = "2026-2-01" }},
		{"非真实公历日", func(q *TransferJobs) { q.Day = "2026-02-29" }},
	}
}

// TestPERTransferJobsInvalidInput 验证非法请求在核对雇佣前返回参数错误。
func TestPERTransferJobsInvalidInput(t *testing.T) {
	for _, tc := range transferJobsInvalidRequests() {
		q := transferJobsRequest()
		tc.change(&q)
		t.Run(tc.name, func(t *testing.T) {
			if err := q.Check([]*ent.HcmPerEmployment{transferJobsSource()}); !errors.Is(err, roles.ErrInvalid) {
				t.Fatalf("非法请求应返回 %v，实际 %v", roles.ErrInvalid, err)
			}
		})
	}
}

// transferJobsRowCase 描述一组应被拒绝的合成雇佣行。
type transferJobsRowCase struct {
	name string                  // 场景名称
	rows []*ent.HcmPerEmployment // 输入雇佣行
}

// TestPERTransferJobsSourceIdentity 验证原单必须唯一且归属原雇主。
func TestPERTransferJobsSourceIdentity(t *testing.T) {
	other, wrong, duplicate := transferJobsSource(), transferJobsSource(), transferJobsSource()
	other.ID, wrong.EmployerKey, duplicate.EmployerKey = 4, "TO", "TO"
	source := transferJobsSource()
	cases := []transferJobsRowCase{
		{"空行集", nil}, {"空行", []*ent.HcmPerEmployment{nil}},
		// 同人其他雇佣和重复记录都不能充当唯一来源。
		{"缺原单", []*ent.HcmPerEmployment{other}},
		{"重复原单", []*ent.HcmPerEmployment{source, duplicate}},
		{"原雇主不符", []*ent.HcmPerEmployment{wrong}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := transferJobsRequest().Check(tc.rows); !errors.Is(err, roles.ErrConflict) {
				t.Fatalf("原单冲突应返回 %v，实际 %v", roles.ErrConflict, err)
			}
		})
	}
}

// TestPERTransferJobsSourceState 验证原单必须早已生效且保持开放。
func TestPERTransferJobsSourceState(t *testing.T) {
	same, future, closed, exited := transferJobsSource(), transferJobsSource(), transferJobsSource(), transferJobsSource()
	same.ValidFrom = same.ValidFrom.AddDate(0, 0, 20)
	future.ValidFrom = future.ValidFrom.AddDate(0, 0, 21)
	closed.ValidUntil, exited.ExitRef = &closed.ValidFrom, new(string)
	cases := []transferJobsRowCase{
		// 原雇佣必须在变动前实际存在。
		{"同日起点", []*ent.HcmPerEmployment{same}}, {"未来起点", []*ent.HcmPerEmployment{future}},
		{"已经截止", []*ent.HcmPerEmployment{closed}}, {"已经退出", []*ent.HcmPerEmployment{exited}},
	}
	for _, tc := range cases {
		if err := transferJobsRequest().Check(tc.rows); !errors.Is(err, roles.ErrConflict) {
			t.Fatalf("%s应返回 %v，实际 %v", tc.name, roles.ErrConflict, err)
		}
	}
}

// transferJobsReceiver 返回接收雇主下一项开放雇佣。
func transferJobsReceiver() *ent.HcmPerEmployment {
	row := transferJobsSource()
	row.ID, row.EmployerKey = 9, "TO"
	return row
}

// TestPERTransferJobsReceiverConflicts 验证接收方在职和未来预约均阻断跨雇主转移。
func TestPERTransferJobsReceiverConflicts(t *testing.T) {
	active, same, future, closing := transferJobsReceiver(), transferJobsReceiver(), transferJobsReceiver(), transferJobsReceiver()
	same.ValidFrom = same.ValidFrom.AddDate(0, 0, 20)
	future.ValidFrom = future.ValidFrom.AddDate(0, 0, 21)
	closing.ValidUntil = &future.ValidFrom
	cases := []transferJobsRowCase{
		// 开放的未来雇佣也会与新关系相交。
		{"当前在职", []*ent.HcmPerEmployment{active}}, {"生效日预约", []*ent.HcmPerEmployment{same}},
		{"未来预约", []*ent.HcmPerEmployment{future}}, {"生效日后截止", []*ent.HcmPerEmployment{closing}},
	}
	for _, tc := range cases {
		rows := append([]*ent.HcmPerEmployment{transferJobsSource()}, tc.rows...)
		if err := transferJobsRequest().Check(rows); !errors.Is(err, roles.ErrConflict) {
			t.Fatalf("%s应返回 %v，实际 %v", tc.name, roles.ErrConflict, err)
		}
	}
}

// TestPERTransferJobsReceiverCutoff 验证生效日或此前截止的接收方关系不冲突。
func TestPERTransferJobsReceiverCutoff(t *testing.T) {
	onDay, earlier := transferJobsReceiver(), transferJobsReceiver()
	onDay.ValidUntil = new(time.Time)
	*onDay.ValidUntil = time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	earlier.ValidUntil = new(time.Time)
	*earlier.ValidUntil = onDay.ValidUntil.AddDate(0, 0, -1)
	rows := []*ent.HcmPerEmployment{transferJobsSource(), onDay, earlier}
	if err := transferJobsRequest().Check(rows); err != nil {
		t.Fatalf("已截止关系不应阻断接收，实际 %v", err)
	}
}

// TestPERTransferJobsIsolation 验证并行雇佣、异人和异企均不影响判定。
func TestPERTransferJobsIsolation(t *testing.T) {
	parallel, person, tenant := transferJobsSource(), transferJobsReceiver(), transferJobsReceiver()
	parallel.ID, person.PersonID, tenant.TenantID = 10, 20, 20
	rows := []*ent.HcmPerEmployment{transferJobsSource(), parallel, person, tenant}
	if err := transferJobsRequest().Check(rows); err != nil {
		t.Fatalf("无关关系不应阻断跨雇主转移，实际 %v", err)
	}
	q := transferJobsRequest()
	q.To = q.From
	if err := q.Check([]*ent.HcmPerEmployment{transferJobsSource(), parallel}); err != nil {
		t.Fatalf("同雇主并行雇佣不应阻断调动，实际 %v", err)
	}
}

// TestPERTransferJobsInputUnchanged 验证判定不改写行内容或切片顺序。
func TestPERTransferJobsInputUnchanged(t *testing.T) {
	source, receiver := transferJobsSource(), transferJobsReceiver()
	beforeSource, beforeReceiver := *source, *receiver
	rows := []*ent.HcmPerEmployment{source, receiver}
	_ = transferJobsRequest().Check(rows)
	unchanged := rows[0] == source && rows[1] == receiver &&
		reflect.DeepEqual(*source, beforeSource) && reflect.DeepEqual(*receiver, beforeReceiver)
	if !unchanged {
		t.Fatal("Check 改写了输入行或切片顺序")
	}
}
