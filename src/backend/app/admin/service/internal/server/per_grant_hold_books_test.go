// 几个启用账套时，待核授权清单要如实标出此刻有没有人能核准，资格与核准接口是同一份。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/pkg/entgo/viewer"
)

// selfLinked 本人首次激活时对上人的员工账号，在任何账套都没有账号办理记录。
func (e *linkBooks) selfLinked(t *testing.T) uint32 {
	t.Helper()
	id, _ := e.account(t, "self_linked", "合成新人")
	// 首次激活开的账号不写账号办理记录，这里撤掉开户接口写的那一条。
	require.Equal(t, 1, e.db.Client.HcmEvent.Delete().Where(hcmevent.EventCode("ACCOUNT_CREATE"), hcmevent.ObjectKey(fmt.Sprint("account:", id))).
		ExecX(viewer.NewSystemViewerContext(t.Context())))
	e.selfBind(t, id)
	return id
}

// selfBind 与首次激活相同，只写关联，不写账号办理记录。
func (e *linkBooks) selfBind(t *testing.T, user uint32) {
	t.Helper()
	e.db.Client.HcmPersonBinding.Create().SetUserID(int64(user)).SetPersonKey(fmt.Sprint("self-", user)).SetBoundAt(time.Now().Add(-time.Second)).
		SetEvidenceRef("activation").ExecX(viewer.NewSystemViewerContext(t.Context()))
}

// pending 当前账套唯一一份待核申请，返回申请号和“暂时无人可以核准”的标记。
func pending(t *testing.T, f *fixture) (string, bool) {
	t.Helper()
	rows, _ := f.call(t, holdRoot, nil, 200)["items"].([]any)
	require.Len(t, rows, 1)
	row := rows[0].(object)
	return row["id"].(string), row["lone"].(bool)
}

// TestPERGrantHoldPartialAdmin 新人在本账套还没有记录时，核准要求管全部启用账套。第二位只管初始账套就没有人能核准，管全后可以核准。
func TestPERGrantHoldPartialAdmin(t *testing.T) {
	e := newLinkBooks(t)
	e.store(t, 4001, "一店")
	user := e.selfLinked(t)
	guardDocket14(t, e.fixture)
	q := directRequest(t, e.fixture, float64(user), "GRANT")
	e.call(t, accessRoot+"preview", q, 200)
	require.Equal(t, "GRANT_HELD", e.call(t, accessRoot+"apply", q, 409)["reason"])
	id, lone := pending(t, e.fixture)
	require.True(t, lone, "没有人能核准时必须标出")
	in := object{"id": id, "userId": user, "proof": "review-5", "independent": true}
	e.second.call(t, holdRoot+"/approve", in, 403)
	// 第二位管全部账套后，同一份申请可以核准，标记随之消失。
	e.coverAll(t)
	_, lone = pending(t, e.second)
	require.False(t, lone)
	e.second.call(t, holdRoot+"/approve", in, 200)
}

// TestPERGrantHoldOtherBook 第二位管理员登记过但没有管到品牌账套时，那里的申请没有人能核准。管到后就有人能核准，不要求管全部账套。
func TestPERGrantHoldOtherBook(t *testing.T) {
	e := newLinkBooks(t)
	e.store(t, 4001, "一店")
	user := e.brandAccount(t)
	e.selfBind(t, user)
	first := e.inBrand(t)
	guardDocket14(t, e.fixture)
	q := directRequest(t, e.fixture, float64(user), "GRANT")
	e.call(t, accessRoot+"preview", q, 200)
	require.Equal(t, "GRANT_HELD", e.call(t, accessRoot+"apply", q, 409)["reason"])
	e.holdInBrand(t)
	_, lone := pending(t, first)
	require.True(t, lone, "没有管到这个账套的管理员不能算")
	// 只多管这一个账套，第二位就能打开同一份清单。
	e.cover(t, e.brands[0], 0)
	second := *e.second
	selectForTest(t, &second, fmt.Sprint(e.brands[0]))
	_, lone = pending(t, &second)
	require.False(t, lone)
}

// holdInBrand 品牌账套也有一份同样的待核申请，两位管理员都在那里的授权目录登记过。
func (e *linkBooks) holdInBrand(t *testing.T) {
	t.Helper()
	db, ctx := e.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmCommand.Query().Where(hcmcommand.ActionCode("GRANT_HOLD")).OnlyX(ctx)
	event := db.HcmEvent.Query().Where(hcmevent.EventCode("GRANT_HOLD")).OnlyX(ctx)
	row := db.HcmCommand.Create().SetTenantID(1).SetBookID(e.brands[0]).SetActorKey(old.ActorKey).SetActionCode(old.ActionCode).
		SetObjectKey(old.ObjectKey).SetRequestKey("brand-hold").SetRequestDigest(old.RequestDigest).SetTraceID("brand-hold").
		SetOutcome(old.Outcome).SetResultRef(old.ResultRef).SaveX(ctx)
	db.HcmEvent.Create().SetTenantID(1).SetBookID(e.brands[0]).SetCommandID(row.ID).SetTraceID(row.TraceID).SetActorKey(row.ActorKey).
		SetObjectKey(row.ObjectKey).SetEventCode(row.ActionCode).SetOutcome(row.Outcome).SetDetails(event.Details).ExecX(ctx)
	// 授权目录只用来认出两位管理员。
	appendRow(t, "PLAT_SCOPE_CATALOG_FILE", object{"tenantId": 1, "bookId": fmt.Sprint(e.brands[0]), "version": "v1", "items": []object{},
		"managers": []object{{"userId": e.ids[0], "personKey": "m1"}, {"userId": e.ids[1], "personKey": "m2"}}})
}
