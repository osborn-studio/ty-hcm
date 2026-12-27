// 验证 0011 完整保护下有真实修订的双人核准、末号发放及重启复核。
package data

import (
	"database/sql"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0031Guard 完成原单预留、取号、复核水位及未知回查。
func TestPER0031Guard(t *testing.T) {
	c, db := seatDatabase(t, 99998)
	q := seatApplication(2)
	if err := reserveNumber(t.Context(), c, q); err != nil {
		t.Fatal(err)
	}
	x := NumberExecution{Request: q, ApprovedRoot: q.Lookup.Root, Phase: "EXECUTING", Proof: "approval"}
	got, err := issueNumber(t, c, x, nil)
	if err != nil || got.Number != "A99999" || got.OwnerID == 0 {
		t.Fatal(got, err)
	}
	// 重启验证计数器、号主、政策与预留归属。
	reloadSeatGuard(t, db)
	x.Phase = "UNKNOWN"
	again, err := issueNumber(t, c, x, nil)
	if err != nil || got != again {
		t.Fatal(again, err)
	}
}

// seatApplication 绑定到测试库的目标公司及同号修订。
func seatApplication(id int64) NumberRequest {
	q := newApplication(id, "ENTRY")
	q.Lookup.Company = "A"
	q.Revision = id
	q.Lookup.Start = "2028-02-01"
	return q
}

// seatDatabase 号段核准与两张新申请分用不同的真实修订。
func seatDatabase(t *testing.T, maximum int32) (*ent.Client, *sql.DB) {
	t.Helper()
	c, db := guardedSeats(t)
	seedFollowup(t, db, followupParents)
	seedFollowup(t, db, seatParents)
	seedFollowup(t, db, seatApprovals)
	// 不直接插入已核政策，开段仍须走正式仓储。
	rule := perstore.NumberRule{TenantID: 1, PolicyID: 71, Series: "staff-no-A", Prefix: "A", Width: 5}
	review := perstore.StaffSeriesReview{Company: "A", Rule: rule, PreparedBy: "actor", CheckedBy: "checker", Complete: true, VerifiedMax: maximum}
	q := SeriesApproval{Zone: "Asia/Shanghai", Review: review, Revision: 1, CheckedAt: seatApplication(2).At}
	if err := startSeries(t, c, q); err != nil {
		t.Fatal(err)
	}
	return c, db
}

// seatParents 合成的独立核对人与两份企业原单。
const seatParents = `INSERT INTO sys_users(id,tenant_id,username) VALUES(2,1,'checker');
 INSERT INTO hcm_account_epoch(user_id) VALUES(2);
 INSERT INTO hcm_person_binding(id,user_id,person_key,evidence_ref,bound_at) VALUES(2,2,'checker','proof','2026-01-01');
 INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key)
 VALUES(2,1,1,'PER','entry2','A'),(3,1,1,'PER','entry3','A');
 INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload)
 VALUES(2,1,1,2,1,1,1,'entry','v1','{}'),(3,1,1,3,1,1,1,'entry','v1','{}');`

// seatApprovals 用两个人的核准版本供岗位、额度和工号按原键查用。
const seatApprovals = `INSERT INTO hcm_per_policy(id,tenant_id,kind,policy_key,valid_from,revision_no,approval_ref,
 digest,spec,maker_binding_id,state) VALUES
 (71,1,'NUMBER','staff-no-A','2026-01-01',1,'proof',repeat('a',64),
 '{"seriesKey":"staff-no-A","companyKey":"A","width":5,"prefix":"A"}',1,'REQUESTED'),
 (72,1,'APPROVAL','post-A','2026-01-01',1,'proof',repeat('b',64),
 '{"companyKey":"A","quotaKey":"quota","subtype":"POST"}',1,'REQUESTED'),
 (73,1,'APPROVAL','capacity-A','2026-01-01',1,'proof',repeat('c',64),
 '{"companyKey":"A","quotaKey":"quota","subtype":"CAPACITY","limit":1}',1,'REQUESTED');
 UPDATE hcm_per_policy SET state='CONFIRMED',version=2,checker_binding_id=2,decision_at='2026-01-01 00:00Z'
 WHERE tenant_id=1 AND id IN (71,72,73);`
