// 公司共享的最后一个号额，同时验证原单结束、跨账竞争和旧单补留。
package data

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0031ReleasePaths 每种结束动作各退一次，重传不能让同一张申请多占或多退。
func TestPER0031ReleasePaths(t *testing.T) {
	for _, reason := range []string{"WITHDRAW", "RETURN", "APPROVAL_END", "CANCEL", "TERMINATE"} {
		t.Run(reason, func(t *testing.T) {
			c, ctx, q := seatPool(t), t.Context(), newSeatOrder(2)
			if err := holdSeat(ctx, c, q); err != nil {
				t.Fatal(err)
			}
			if err := holdSeat(ctx, c, newSeatOrder(3)); !errors.Is(err, perstore.ErrNumberOverflow) {
				t.Fatal("后单抢到末号或误报用尽", err)
			}
			// 另一份退还依据不能覆盖已生效的退还记录。
			r := SeatRelease{Reason: reason, Proof: "end-" + reason, Number: q.Number, At: q.Number.At}
			repeatSeatReturn(t, c, q, r)
			r.Proof = "other"
			if err := returnSeats(t, c, q.Document, r); !errors.Is(err, orgfacts.ErrConflict) {
				t.Fatal("错凭据重放", err)
			}
			once0031(t, c)
		})
	}
}

// once0031 实读两片编制、单份预留各只修改一次，然后重新申请末号。
func once0031(t *testing.T, c *ent.Client) {
	t.Helper()
	ctx := t.Context()
	h := c.HcmPerNumberHold.Query().OnlyX(ctx)
	n := c.HcmPerSeat.Query().Where(hcmperseat.RevisionID(2), hcmperseat.Version(2), hcmperseat.State("RELEASED")).CountX(ctx)
	if h.State != "RETURNED" || h.Version != 2 || n != 2 || c.HcmPerStaffOwner.Query().ExistX(ctx) {
		t.Fatal("重复退还或产生实发", h.Version, n)
	}
	checkNumberReturned(t, c)
	next := c.HcmPerNumberHold.Query().Where(hcmpernumberhold.EndedAtIsNil()).OnlyX(ctx)
	if next.CaseID != 3 || next.AcceptSeq != 2 || next.State != "RESERVED" {
		t.Fatal("后单没有按新受理序取得唯一余额")
	}
}

// secondBook0031 同一家公司另一账套和门店，各有独立岗位和空缺编制。
const secondBook0031 = `INSERT INTO hcm_book(id,tenant_id,code,name,time_zone) VALUES(2,1,'B','乙账','Asia/Shanghai');
 INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key) VALUES(4,1,2,'PER','entry4','A');
 INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload)
 VALUES(4,1,2,4,1,1,1,'entry','v1','{}');
 INSERT INTO sys_org_units(id,tenant_id,name,code) VALUES(12,1,'合成二店','B');
 INSERT INTO hcm_org_version(tenant_id,org_id,kind,name,code,status,valid_from,effective_at,approval_id,actor_id,evidence)
 VALUES(1,12,'STORE','合成二店','B','ON','2026-01-01','2025-12-31 16:00Z','initial-12',1,'approved');
 INSERT INTO sys_positions(id,tenant_id,name,code,org_unit_id) VALUES(12,1,'合成二岗','P12',12);
 INSERT INTO hcm_per_policy(id,tenant_id,kind,policy_key,valid_from,revision_no,approval_ref,digest,spec,maker_binding_id,state) VALUES
 (74,1,'APPROVAL','post-B','2026-01-01',1,'proof',repeat('d',64),'{"companyKey":"A","quotaKey":"other","subtype":"POST"}',1,'REQUESTED'),
 (75,1,'APPROVAL','capacity-B','2026-01-01',1,'proof',repeat('e',64),'{"companyKey":"A","quotaKey":"other","subtype":"CAPACITY","limit":1}',1,'REQUESTED');
 UPDATE hcm_per_policy SET state='CONFIRMED',version=2,checker_binding_id=2,decision_at='2026-01-01 00:00Z'
 WHERE tenant_id=1 AND id IN (74,75);
 INSERT INTO hcm_per_post_version(id,tenant_id,policy_id,company_key,employer_key,book_id,org_id,org_version_id,
 department_id,position_key,position_id,location_key,quota_key,valid_from,valid_until)
 SELECT 14,tenant_id,74,'A','A',2,org_id,id,org_id,'other-post',12,'other-store','other',valid_from,valid_until
 FROM hcm_org_version WHERE tenant_id=1 AND org_id=12;
 INSERT INTO hcm_per_capacity(id,tenant_id,company_key,org_id,position_key,quota_key,limit_count,policy_id,valid_from)
 VALUES(83,1,'A',12,'other-post','other',1,75,'2028-02-01');`

// TestPER0031Books 对调两个账套的受理顺序，未受理的一方原本确有编制可占。
func TestPER0031Books(t *testing.T) {
	for _, book := range []int64{1, 2} {
		c, db := seatDatabase(t, 99998)
		seedFollowup(t, db, seatSources)
		seedFollowup(t, db, secondBook0031)
		a, b := newSeatOrder(2), newSeatOrder(4)
		b.Document.BookID = 2
		b.Jobs[0].OrgID, b.Jobs[0].Position, b.Jobs[0].Need.Quota = 12, "other-post", "other"
		if book == 2 {
			a, b = b, a
		}
		// 先到者合法退出后，后一账套和门店可重提。
		crossBooks0031(t, c, a, b)
		reloadSeatGuard(t, db)
	}
}

// crossBooks0031 败方既无号额也无任何席位，首次退后才能取得同一公司余量。
func crossBooks0031(t *testing.T, c *ent.Client, a, b SeatOrder) {
	t.Helper()
	ctx := t.Context()
	if err := holdSeat(ctx, c, a); err != nil {
		t.Fatal(err)
	}
	if err := holdSeat(ctx, c, b); !errors.Is(err, perstore.ErrNumberOverflow) {
		t.Fatal("跨账超留", err)
	}
	if c.HcmPerNumberHold.Query().OnlyX(ctx).RevisionID != a.Document.RevisionID || c.HcmPerSeat.Query().Where(hcmperseat.OriginBookID(b.Document.BookID)).ExistX(ctx) {
		t.Fatal("后单留下占用")
	}
	// 验证同一份原单在原账套后来确实能领到号和席位。
	repeatSeatReturn(t, c, a, SeatRelease{Number: a.Number, At: a.Number.At, Proof: "close-a", Reason: "CANCEL"})
	if err := holdSeat(ctx, c, b); err != nil {
		t.Fatal(err)
	}
	next := c.HcmPerNumberHold.Query().Where(hcmpernumberhold.EndedAtIsNil()).OnlyX(ctx)
	if next.RevisionID != b.Document.RevisionID || !c.HcmPerSeat.Query().Where(hcmperseat.OriginBookID(b.Document.BookID), hcmperseat.State("HELD")).ExistX(ctx) {
		t.Fatal("释放后未留给后单")
	}
}

// TestPER0031LegacyPriority 两份已批准未预留按原受理次序重核，等待的旧单优先于所有新申请。
func TestPER0031LegacyPriority(t *testing.T) {
	for _, kinds := range [][2]string{{"ENTRY", "ENTRY"}, {"ENTRY", "TRANSFER"}, {"TRANSFER", "ENTRY"}} {
		t.Run(kinds[0]+"-"+kinds[1], func(t *testing.T) {
			c := prepareNumbers(t, 42)
			claim := archiveClaim()
			claim.Number = "J99998"
			if err := tryOwner(t.Context(), c, claim); err != nil {
				t.Fatal(err)
			}
			first, last := newApplication(7, kinds[0]), newApplication(8, kinds[1])
			// 故意倒排，按原受理序而非本次上报的先后核准。
			q := reviewedNumbers(t, c, 99998, []perstore.NumberCandidate{oldNumber(last, 2), oldNumber(first, 1)})
			queue, err := recheckNumbers(t, c, q)
			if err != nil || queue.Results[first.Revision] != "RESERVED" || queue.Results[last.Revision] != "WAITING" || queue.Exhausted {
				t.Fatal("未按受理次序补留", queue, err)
			}
			promote0031(t, c, first, last)
		})
	}
}

// promote0031 待核只读，前单查实未用并合法结束后，等候原单取得唯一剩余资格。
func promote0031(t *testing.T, c *ent.Client, first, last NumberRequest) {
	t.Helper()
	ctx := t.Context()
	x := NumberExecution{Request: first, ApprovedRoot: first.Lookup.Root, Phase: "UNKNOWN", Proof: "approved-first"}
	if _, err := issueNumber(t, c, x, nil); !errors.Is(err, perstore.ErrSeriesChanged) {
		t.Fatal("未知结果被推断为可发号", err)
	}
	if reserveNumber(ctx, c, last) == nil || c.HcmPerStaffOwner.Query().CountX(ctx) != 1 || c.HcmPerNumberHold.Query().Where(hcmpernumberhold.EndedAtIsNil()).CountX(ctx) != 2 {
		t.Fatal("提前释放或发号")
	}
	// 调用合法结束步骤两次，第二次只读。
	for range 2 {
		if err := releaseNumber(ctx, c, first, "TERMINATE"); err != nil {
			t.Fatal(err)
		}
	}
	h := c.HcmPerNumberHold.Query().Where(hcmpernumberhold.EndedAtIsNil()).OnlyX(ctx)
	if h.RevisionID != last.Revision || h.AcceptSeq != 2 || h.State != "RESERVED" || h.Version != 2 {
		t.Fatal("未按原受理资格唯一补留", h.State, h.Version)
	}
	closeTail0031(t, c, first, last)
}

// closeTail0031 已经查实成功时回查原结果，不补发、不释放，也不能用终止旧链领新号。
func closeTail0031(t *testing.T, c *ent.Client, first, last NumberRequest) {
	t.Helper()
	ctx := t.Context()
	if err := reserveNumber(ctx, c, newApplication(9, "ENTRY")); !errors.Is(err, perstore.ErrNumberOverflow) {
		t.Fatal("新申请抢走尾号", err)
	}
	issued0030(t, c, last, "J99999")
	if releaseNumber(ctx, c, last, "TERMINATE") == nil || reserveNumber(ctx, c, first) == nil {
		t.Fatal("逆转已用号或复活已退资格")
	}
	// 两份永久所有权只有原册号及这一次新发。
	if c.HcmPerStaffOwner.Query().CountX(ctx) != 2 || c.HcmPerCounter.Query().OnlyX(ctx).NextValue != 100000 {
		t.Fatal("末号回绕或重复发号")
	}
}

// TestPER0031MixedRelease 推迟已退片与终止已退片并存，任一错误凭据均不可借另一片放行。
func TestPER0031MixedRelease(t *testing.T) {
	at := newSeatOrder(2).Number.At
	delay, stop := "delay", "terminate"
	rows := []*ent.HcmPerSeat{
		{State: "RELEASED", ReleaseRef: &delay, ReleasedAt: &at},
		{State: "RELEASED", ReleaseRef: &stop, ReleasedAt: &at},
	}
	// 两种依据独立生效，全部退完也要逐片核原件。
	if held, err := remainingSeats(rows, map[string]bool{delay: true, stop: true}); err != nil || len(held) != 0 {
		t.Fatal("合法历史被拒或重复释放", err)
	}
	for _, proof := range []string{delay, stop} {
		if _, err := remainingSeats(rows, map[string]bool{proof: true}); !errors.Is(err, orgfacts.ErrConflict) {
			t.Fatal("混用退还凭据", proof, err)
		}
	}
}
