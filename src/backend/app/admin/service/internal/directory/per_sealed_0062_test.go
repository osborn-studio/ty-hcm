// 在真实人员命令和工作锁内联查密文、备注和回执，重复请求不重复密封。
package directory

import (
	"crypto/rand"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernote"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// TestPER0062StoredText 真实企业登记按工作版追加一次，重复写入不增加密文本或事件。
func TestPER0062StoredText(t *testing.T) {
	db, in := note62(t)
	text := "合成工作已交接"
	in.Note, in.Clear, in.Confirm = &text, false, false
	repo := enterprise62(t, db)
	access := SelfAccess{User: identity.Actor{TenantID: 1, UserID: 1, MembershipID: 1, BookID: 2}}
	input := noteInput62{day: "2028-01-01", seal: access.WorkNoteSeal(repo)}
	for range 2 {
		if err := writeNote62(t, db, in, input); err != nil {
			t.Fatal(err)
		}
	}
	// 只有一行密文、一个用途和一条事件，与实际工作和命令一致。
	ctx := t.Context()
	n := db.HcmPerNote.Query().Where(hcmpernote.Edition(2)).OnlyX(ctx)
	s := db.HcmPerSecret.Query().OnlyX(ctx)
	if n.EmploymentID != 5 || n.SecretID == nil || *n.SecretID != s.ID || s.CommandID == nil || *s.CommandID != n.CommandID || s.Item != "NOTE" || n.Cleared {
		t.Fatal("备注不对应密文")
	}
	if db.HcmPerRetention.Query().CountX(ctx) != 1 || db.HcmEvent.Query().CountX(ctx) != 1 || db.HcmCommand.Query().CountX(ctx) != 1 {
		t.Fatal("重复登记")
	}
}

// enterprise62 生成合成密钥和已核在职归属，不读取机器上的真实材料。
func enterprise62(t *testing.T, db *ent.Client) data.SecretRepo {
	t.Helper()
	ctx := t.Context()
	db.HcmPerPerson.Create().SetID(9).SetTenantID(1).SetOriginBookID(2).SetRevisionID(4).SetPersonKey("甲").SetPersonNo("0007").
		SetDisplayName("合成甲").SetState("ACTIVE").SetProofRef("合成").ExecX(ctx)
	db.HcmPerEmployment.Create().SetID(5).SetTenantID(1).SetOriginBookID(2).SetRevisionID(4).SetEmploymentNo("E5").SetPersonID(9).
		SetEmployerKey("公司").SetRelationKind("LABOR").SetRelationProof("依据").SetLastEventID(4).SetValidFrom(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)).ExecX(ctx)
	// 和 0019 使用同一登记校验。
	v := envelope.EnvelopeKeys{Tenant: 1, Version: 1}
	rand.Read(v.MatchKey[:])
	rand.Read(v.SealKey[:])
	v.SealCheck, v.MatchCheck = v.Checks()
	rows := []data.SecretKey{{Item: "NOTE", Keys: v}}
	defer clear(rows)
	keys, err := data.NewSecretKeys(rows)
	if err != nil {
		t.Fatal(err)
	}
	return data.SecretRepo{Keys: keys, DB: db}
}
