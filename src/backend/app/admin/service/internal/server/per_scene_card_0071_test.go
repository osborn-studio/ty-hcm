package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
)

// TestPER0071OwnCard 已到岗员工即使获换卡权也不能拿同事的合法依据改自己的卡。
func TestPER0071OwnCard(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: cardCatalog27})
	one := x.employ0037(t, formalApplicant0037{})
	prior := x.known0037(t, one.PersonID)
	user := x.db.Client.User.GetX(x.ctx, prior.owner.User)
	// 模拟已转为普通账号的员工，避免专用登录在授权前就被拒绝。
	x.db.Client.HcmPerEntryAccess.Update().Where(hcmperentryaccess.UserID(int64(prior.owner.User))).SetDedicated(false).ExecX(x.ctx)
	perDirect(t, x.fixture, prior.owner.User, "card_edit")
	perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	who := perLoginHTTP(t, x.fixture, object{"username": *user.Username, "password": x.logins[prior.source.SubjectKey], "grant_type": "password"})
	who.call(t, "routes", nil, 200)
	x.rejectOwnCard71(t, who, prior)
}

// rejectOwnCard71 同事可取依据，本人不得提交或留下核对单。
func (x *formal0037) rejectOwnCard71(t *testing.T, who *fixture, prior *known0037) {
	read := object{"personId": fmt.Sprint(prior.person.ID)}
	basis := x.reader.call(t, cardPath27+"basis", read, 200)
	// 使用原卡照片和本人姓名，绕开前端直接请求提交。
	photo, edition := x.cardPhoto27(t, prior.person.ID)
	in := object{"personId": read["personId"], "requestId": rand.Text(), "basis": basis["basis"], "bank": "工商银行",
		"number": "0000123412341234", "holder": prior.person.DisplayName, "photoId": fmt.Sprint(photo), "photoEdition": fmt.Sprint(edition), "reason": "本人换卡"}
	old := x.cardCurrent27(t, prior.person.ID)
	count := x.db.Client.HcmPerReview.Query().CountX(x.ctx)
	who.call(t, cardPath27+"basis", read, 403)
	who.call(t, cardPath27+"submit", in, 403)
	require.Equal(t, count, x.db.Client.HcmPerReview.Query().CountX(x.ctx))
	require.Equal(t, old.ID, x.cardCurrent27(t, prior.person.ID).ID)
}
