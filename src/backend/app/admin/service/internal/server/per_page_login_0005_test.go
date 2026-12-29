// 单独发单的登录名核实仅使用本经办已核的合成登记。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"testing"
)

// TestPERPage0005Login 不能仅凭登录名读取账号或第三人的登记。
func TestPERPage0005Login(t *testing.T) {
	x := startFormal0037(t)
	db, ctx, id := x.db.Client, x.ctx, x.checkerHR.User.UserID
	person := db.HcmPersonBinding.Query().Where(b.UserID(int64(id)), b.EndedAtIsNil()).OnlyX(ctx)
	in := issueInput23{Key: rand.Text(), Login: *db.User.GetX(ctx, id).Username, Name: x.person.Name, Company: x.person.Company}
	seedVerifiedSubject23(t, x, person.PersonKey, in)
	const path = "enterprise-personnel/drafts/login"
	q := object{"store": "4001", "company": in.Company, "login": in.Login, "name": in.Name}
	// 调用方自行核对姓名和公司，服务端仅返回可用的登记键。
	require.Equal(t, object{"state": "EXISTING", "registration": in.Key}, x.reader.call(t, path, q, 200))
	q["name"] = "合成其他人"
	require.Equal(t, object{"state": "TAKEN"}, x.reader.call(t, path, q, 200))
	q["name"] = in.Name
	db.HcmPerRegistration.Update().SetIssuerMember(int64(x.checkerHR.User.MembershipID)).ExecX(ctx)
	require.Equal(t, object{"state": "TAKEN"}, x.reader.call(t, path, q, 200))
}
