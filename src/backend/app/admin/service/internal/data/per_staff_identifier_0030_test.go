// 旧号只在 STAFF 中存在也须核实实际人员根，不能靠输入的本人声明。
package data

import (
	"errors"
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
