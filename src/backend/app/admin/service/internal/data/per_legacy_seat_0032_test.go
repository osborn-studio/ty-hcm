// 按核准旧件与实际占用逐行对照，实占一席和 FTE 独立。
package data

import (
	"errors"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// legacyApproval32 旧流程的实际冻结字段来自送审时确认的原始批准件。
const legacyApproval32 = `INSERT INTO hcm_flow_rule
 (id,tenant_id,book_id,rule_key,revision_no,company_key,business_code,form_key,scope_spec,nodes,published_by,valid_from,valid_until)
 VALUES (10,1,1,'review',1,'A','PER','entry','{}','[{}]',1,'2028-01-01','2029-01-01');`

// legacySeat32 份额与单位均保留原值。口径不明时不能仅按单位名去前缀。
func legacySeat32(t *testing.T, unit, amount, approved string) *ent.Client {
	t.Helper()
	c, db := seatDatabase(t, 99997)
	seedFollowup(t, db, strings.ReplaceAll(seatSources, "'quota',1,73", "'quota',2,73"))
	seedFollowup(t, db, legacyWork32(amount))
	seedFollowup(t, db, legacyApproval32)
	// 采用旧版送审快照和原工作，数据库检查段、占用凭据及期间。
	_, err := db.ExecContext(t.Context(), `UPDATE hcm_revision SET approval_state='APPROVED',submitted_at='2028-02-01',
 snapshot=jsonb_build_object('seat',jsonb_build_object('bookId','1','company','A','store','11','segmentNo','segment',
 'quota','quota','unit',$1::text,'amount',$2::text,'share','share','arrivalDate','2028-02-01','reserve',true)),
 flow_rule_id=10,submitter_binding_id=1,accept_no='R-1' WHERE id=1`, approved, amount)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), `INSERT INTO hcm_per_seat(tenant_id,origin_book_id,revision_id,segment_no,quota_key,
 unit_key,occupancy_key,share_key,amount,state,segment_id,valid_from,valid_until)
 VALUES (1,1,1,'segment','quota',$1,'unit','share',$2,'USED',41,'2028-02-01','2028-03-01')`, unit, amount)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// legacyWork32 旧工作折算量与原占用保持相同口径。
func legacyWork32(amount string) string {
	if amount == "0.5" {
		return strings.Replace(followupWork, "'share','1'", "'share','0.5'", 1)
	}
	return followupWork
}

// TestPER0032LegacyUnit 发单、重放都只能使用第二席，另一申请不能再占。
func TestPER0032LegacyUnit(t *testing.T) {
	for _, tc := range [][2]string{{"U1", "1"}, {"1", "0.5"}} {
		t.Run(tc[0], func(t *testing.T) {
			c, ctx := legacySeat32(t, tc[0], tc[1], tc[0]), t.Context()
			if err := holdSeat(ctx, c, newSeatOrder(2)); err != nil {
				t.Fatal("旧实占阻断空闲第二席", err)
			}
			if err := holdSeat(ctx, c, newSeatOrder(2)); err != nil {
				t.Fatal("重试", err)
			}
			// 原单位不改名、不拆份额，不得再向第三个申请人发放。
			old := c.HcmPerSeat.Query().Where(s.RevisionID(1)).OnlyX(ctx)
			if old.UnitKey != tc[0] || old.Amount != tc[1] || c.HcmPerSeat.Query().Where(s.RevisionID(2), s.UnitKey("2"), s.Amount("1")).CountX(ctx) != 2 {
				t.Fatal("旧值被改或新席位重复")
			}
			if err := holdSeat(ctx, c, newSeatOrder(3)); err == nil {
				t.Fatal("超过两席")
			}
		})
	}
}

// TestPER0032LegacyMismatch 旧件核准 U2，实占却写 U1，不能据此分配。
func TestPER0032LegacyMismatch(t *testing.T) {
	c := legacySeat32(t, "U1", "1", "U2")
	if err := holdSeat(t.Context(), c, newSeatOrder(2)); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("未核实原件", err)
	}
}
