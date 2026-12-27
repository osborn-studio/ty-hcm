// 旧号只在 STAFF 中存在也须核实实际人员根，不能靠输入的本人声明。
package data

import (
	"errors"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// seedStaffIdentity 合成两名在职主体及一份已核准的历史合并别名。
func seedStaffIdentity(t *testing.T, c *ent.Client, id int64, company string) {
	t.Helper()
	db := followupFixtureConn(t, c)
	seedFollowup(t, db, followupParents)
	seedFollowup(t, db, `INSERT INTO hcm_per_person(id,tenant_id,origin_book_id,revision_id,person_key,person_no,display_name,state,proof_ref,canonical_id)
    VALUES(11,1,1,1,'worker','0011','甲','ACTIVE','proof',NULL),(12,1,1,1,'other','0012','乙','ACTIVE','proof',NULL),
    (13,1,1,1,'former','0013','丙','MERGED','proof',11)`)
	err := c.HcmPerIdentifier.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(1).SetValidFrom(newApplication(1, "ENTRY").At).
		SetPersonID(id).SetKind("STAFF").SetNamespace(company).SetSourceKey("staff").SetValueKey("0007").SetProofRef("proof").Exec(t.Context())
	if err != nil {
		t.Fatal(err)
	}
}

// TestPER0030Identifier 无号主时仍拦住在职其他人的存量工号。
func TestPER0030Identifier(t *testing.T) {
	c := staffDatabase(t)
	seedStaffIdentity(t, c, 12, "J")
	if err := tryOwner(t.Context(), c, archiveClaim()); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("认领其他人的在职标识", err)
	}
	if any, err := c.HcmPerStaffOwner.Query().Exist(t.Context()); err != nil || any {
		t.Fatal("生成了错误号主", err)
	}
}

// TestPER0030IdentifierRoot 同一根的合并别名可认领，其他公司同号不妨碍。
func TestPER0030IdentifierRoot(t *testing.T) {
	for _, company := range []string{"J", "Y"} {
		c := staffDatabase(t)
		id := int64(13)
		if company == "Y" {
			id = 12
		}
		seedStaffIdentity(t, c, id, company)
		if err := tryOwner(t.Context(), c, archiveClaim()); err != nil {
			t.Fatal("误拒同根或跨公司", company, err)
		}
	}
}

// TestPER0031ReuseIdentifier 核准后出现他人标识，返聘不得只凭已认领号主沿用。
func TestPER0031ReuseIdentifier(t *testing.T) {
	c := prepareNumbers(t, 99999)
	claim := archiveClaim()
	if err := tryOwner(t.Context(), c, claim); err != nil {
		t.Fatal(err)
	}
	seedStaffIdentity(t, c, 12, "J")
	q := newApplication(1, "ENTRY")
	q.Lookup.Root, q.Lookup.Rehire, q.Lookup.CanRead = claim.Subject, true, true
	q.Lookup.History = []perstore.StaffWork{{TenantID: 1, Company: claim.Company, Root: claim.Subject, Number: claim.Number, Period: claim.Period, Confirmed: true}}
	if err := reserveNumber(t.Context(), c, q); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("按号主绕过异人标识", err)
	}
}

// TestPER0030Permanent 即使没有现行标识，永久号主仍独立阻断同公司同号转给他人。
func TestPER0030Permanent(t *testing.T) {
	c, db := guardedSeats(t)
	seedFollowup(t, db, followupParents)
	ctx, q := t.Context(), archiveClaim()
	q.RevisionID, q.Company = 1, "A"
	if err := tryOwner(ctx, c, q); err != nil {
		t.Fatal(err)
	}
	// 没有 STAFF 行可用作拦截，只改变申请人。
	q.Subject = "other"
	if err := tryOwner(ctx, c, q); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("丢失永久号主", err)
	}
	if h := c.HcmPerStaffOwner.Query().OnlyX(ctx); h.SubjectKey != "worker" {
		t.Fatal(h)
	}
}

// TestPER0030Unapproved 未经核准的修订不能给旧标识挂替代标记。
func TestPER0030Unapproved(t *testing.T) {
	c, _ := guardedSeats(t)
	seedStaffIdentity(t, c, 12, "A")
	ctx := t.Context()
	row := c.HcmPerIdentifier.Query().OnlyX(ctx)
	err := c.HcmPerIdentifier.UpdateOne(row).SetReplacedBy(1).AddVersion(1).Exec(ctx)
	if err == nil || !strings.Contains(err.Error(), "未核准号码更正") {
		t.Fatal("未拦未核修订", err)
	}
	if c.HcmPerIdentifier.GetX(ctx, row.ID).ReplacedBy != nil {
		t.Fatal("留下错误替代标记")
	}
}
