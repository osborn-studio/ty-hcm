// 名册和切片复用真实工作主号。历史工作仍挂在旧人，只有在本公司本工作的别号允许命中。
package directory

import (
	"context"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// employment61 工作从 2026 年开始，2027 年初切主号。姓名与当期根走正式保留人。
func employment61(t *testing.T) (context.Context, *ent.Client, DailyAssignment) {
	t.Helper()
	ctx, db := data60(t)
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	matrixRow13(db, 1, per.InitialFieldMatrix()).ExecX(ctx)
	db.HcmPerPerson.Create().SetID(11).SetTenantID(1).SetOriginBookID(8).SetRevisionID(4).SetPersonKey("原人").SetPersonNo("0001").
		SetDisplayName("合成原人").SetState("MERGED").SetCanonicalID(12).SetProofRef("original").ExecX(ctx)
	db.HcmPerPerson.Create().SetID(12).SetTenantID(1).SetOriginBookID(8).SetRevisionID(4).SetPersonKey("保留人").SetPersonNo("0002").
		SetDisplayName("合成保留人").SetState("ACTIVE").SetProofRef("kept").ExecX(ctx)
	// 入职日单独保留，不作为实际起段日。
	db.HcmPerEmployment.Create().SetID(31).SetTenantID(1).SetOriginBookID(8).SetRevisionID(4).SetEmploymentNo("0009").SetPersonID(11).
		SetEmployerKey("company").SetRelationKind("LABOR").SetRelationProof("已核").SetLastEventID(4).SetValidFrom(day).SetHiredOn(day.AddDate(-1, 0, 0)).ExecX(ctx)
	segment61(ctx, db, day)
	number61(ctx, db, "0003", 61)
	number61(ctx, db, "0007", 62)
	number61(ctx, db, "0088", 63)
	return ctx, db, rows61()[0]
}

// segment61 输入展示列中故意携带不同的姓名、工号和岗位键，必须由真实段替换。
func segment61(ctx context.Context, db *ent.Client, from time.Time) {
	db.HcmPerSegment.Create().SetID(1).SetTenantID(1).SetValidFrom(from).SetOriginBookID(8).SetRevisionID(4).SetSegmentNo("segment").
		SetEmploymentID(31).SetKind("PRIMARY").SetOrgID(11).SetWorksiteKey("shop").SetSiteZone("Asia/Shanghai").SetPositionKey("post").
		SetShareKey("share").SetFte("1").SetQuotaKey("quota").SetOccupancyKey("unit").SetPayGroup("组").SetPayorKey("company").
		SetCurrency("CNY").SetProofRef("proof").SetSeatExempt(false).ExecX(ctx)
}

// number61 主号交界和合法别号均保留原持有人与标识。
func number61(ctx context.Context, db *ent.Client, number string, id int64) {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	db.HcmPerStaffOwner.Create().SetID(id).SetTenantID(1).SetCompanyKey("company").SetStaffNo(number).SetSubjectKey("原人").SetRevisionID(4).SetProofKey("proof").ExecX(ctx)
	db.HcmPerIdentifier.Create().SetID(id).SetTenantID(1).SetOriginBookID(8).SetRevisionID(4).SetValidFrom(day).SetKind("STAFF").SetNamespace("company").
		SetSourceKey(number).SetValueKey(number).SetProofRef("proof").SetPersonID(11).ExecX(ctx)
	u := db.HcmPerStaffUse.Create().SetTenantID(1).SetID(id).SetOriginBookID(8).SetRevisionID(4).SetEmploymentID(31).SetCompanyKey("company").
		SetPersonID(12).SetOwnerID(id).SetIdentifierID(id).SetRole("WORK").SetValidFrom(day)
	// 别号与主号可共存，但不能增加工作数。
	switch id {
	case 61:
		u.SetValidUntil(day.AddDate(1, 0, 0))
	case 62:
		u.SetValidFrom(day.AddDate(1, 0, 0))
	case 63:
		u.SetRole("ALIAS")
	}
	u.ExecX(ctx)
}

// TestPER0061StoredRoot 用原人登记的工作只计保留人。旧号、别号和完整姓名命中同一工作。
func TestPER0061StoredRoot(t *testing.T) {
	ctx, db, row := employment61(t)
	row.Work.Fields["staffNo"] = "伪号"
	b := rosterBasis()
	b.Today = row.Request.Date
	got, err := b.ProjectStored(ctx, db, []DailyAssignment{row})
	if err != nil || len(got.Works) != 1 {
		t.Fatal("原号读取", err)
	}
	w := got.Works[0]
	if w.Root != "保留人" || w.Job != "0009" || w.Segment != "segment" || w.Entry != "2025-01-01" || w.Fields["staffNo"] != "0007" {
		t.Fatal("未按有效工作取主号")
	}
	// 每个获准的查找条件仍然只返回这一份工作。
	for _, search := range []string{"0003", "0088", "合成保留人"} {
		page, e := got.Page(per.DailyQuery{Search: search, Day: b.Today})
		if e != nil || page.Total != 1 || page.Jobs != 1 {
			t.Fatal("原号全匹配", e)
		}
	}
}

// TestPER0061StoredMismatch 主号缺一天、标识借号或实际工作换店必须阻断。
func TestPER0061StoredMismatch(t *testing.T) {
	ctx, db, row := employment61(t)
	b := rosterBasis()
	b.Today = row.Request.Date
	wrong := row
	wrong.Org = 10
	if _, err := b.ProjectStored(ctx, db, []DailyAssignment{wrong}); err == nil {
		t.Fatal("错店")
	}
	db.HcmPerStaffUse.UpdateOneID(62).SetIdentifierID(61).ExecX(ctx)
	if _, err := b.ProjectStored(ctx, db, []DailyAssignment{row}); err == nil {
		t.Fatal("借号")
	}
	// 查询日仍有号时也不能放行工作全期的空档。
	db.HcmPerStaffUse.UpdateOneID(62).SetIdentifierID(62).ExecX(ctx)
	db.HcmPerStaffUse.UpdateOneID(61).SetValidUntil(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)).ExecX(ctx)
	if _, err := b.ProjectStored(ctx, db, []DailyAssignment{row}); err == nil {
		t.Fatal("主号断裂")
	}
}

// TestPER0061StoredSelf 已归并的本人与原号主同一自然人，不能借旧登录键给自己办事。
func TestPER0061StoredSelf(t *testing.T) {
	ctx, db, row := employment61(t)
	row.Request.Actor = "原人"
	b := rosterBasis()
	b.Today = row.Request.Date
	if v, err := b.ProjectStored(ctx, db, []DailyAssignment{row}); err == nil || len(v.Works) > 0 {
		t.Fatal("旧登录键借权")
	}
}
