// PRD P64、P65、P77 经真实 HTTP 复核版本冲突、只读历史和负责人缺位后的配置。
package server_test

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// salaryChange13 让乙店在真实公司初版上单独开放工资，并保留第一次确认前的请求。
func salaryChange13(t *testing.T, l *fieldLab13) object {
	t.Helper()
	l.appoint13(t)
	l.initMatrix13(t)
	q := form13(t, l.reader, 4002)
	matrixCells13(q, "storeView")["salary"] = "read"
	preview13(t, l.reader, q)
	q["reason"] = "乙店核算授权"
	return q
}

// TestPER0013P64History 恢复后旧预览不能覆盖继承版，两次变更各自留原因及前后值。
func TestPER0013P64History(t *testing.T) {
	l := newFieldLab13(t)
	q := salaryChange13(t, l)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), l.db.Client
	// 空白原因不得创建店版，使用原预览补齐原因后才允许保存。
	q["reason"] = "  "
	l.reader.call(t, fieldsPath13+"save", q, 400)
	require.Equal(t, 1, db.HcmPerFieldPolicy.Query().CountX(ctx))
	q["reason"] = "乙店核算授权"
	first := l.reader.call(t, fieldsPath13+"save", q, 200)
	l.changeCompany13(t)
	stale := form13(t, l.checker, 4002)
	matrixCells13(stale, "storeView")["exitReason"] = "read"
	preview13(t, l.checker, stale)
	// 恢复之后旧页不能再改，重新查询只得到公司设置。
	l.restore13(t)
	l.checker.call(t, fieldsPath13+"save", stale, 409)
	require.Equal(t, "none", matrixCells13(form13(t, l.checker, 4002), "storeView")["salary"])
	l.checkHistoryP64(t, first)
}

// checkHistoryP64 分别按原命令和恢复命令定位工资单元格，核实改写尝试没有新增历史。
func (l *fieldLab13) checkHistoryP64(t *testing.T, first object) {
	t.Helper()
	query := object{"scope": object{"companyKey": "A", "orgId": 4002}, "field": "salary", "duty": "storeView"}
	page := l.checker.call(t, fieldsPath13+"history", query, 200)
	require.Equal(t, "2", page["total"])
	rows := page["items"].([]any)
	require.Len(t, rows, 2)
	// 同一格先打开再收回，历史原值不随现值改写。
	open, restore := rows[1].(object), rows[0].(object)
	require.Equal(t, first["commandId"], open["commandId"])
	require.Equal(t, "乙店核算授权", open["reason"])
	require.Equal(t, "合成资料设置", restore["reason"])
	require.Contains(t, open["differences"], object{"duty": "storeView", "field": "salary", "before": "none", "after": "read"})
	require.Contains(t, restore["differences"], object{"duty": "storeView", "field": "salary", "before": "read", "after": "none"})
	// 历史不提供删除命令，查询也不能夹带更新请求。
	require.Equal(t, 404, personnelHTTPCode(t, l.checker, fieldsPath13+"history/delete", object{"commandId": open["commandId"]}))
	l.checker.call(t, fieldsPath13+"history", object{"scope": query["scope"], "commandId": open["commandId"], "updateMask": "reason", "reason": "改写"}, 400)
	require.Equal(t, page, l.checker.call(t, fieldsPath13+"history", query, 200))
	l.verifySalary13(t, false)
}

// TestPER0013P64StalePage 恢复沿用后，已打开的人员页不能读旧详情或写入旧备注。
func TestPER0013P64StalePage(t *testing.T) {
	a, spec := liveRoster(t)
	store := matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}
	store.fields["storeView"]["salary"] = "read"
	store.save(t, a)
	in := noteInput(t, a, spec["arrivalDate"])
	target := in["target"].(object)
	a.reader.call(t, rosterPath+"detail", target, 200)
	// 不动员工本身，只更换门店配置版。
	(matrixRecord12{4001, "INHERIT", per.InitialFieldMatrix()}).save(t, a)
	fieldClosed(t, a.reader.call(t, rosterPath+"detail", target, 409))
	fieldClosed(t, a.reader.call(t, rosterPath+"note", in, 404))
	person := a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	require.EqualValues(t, 1, person.Version)
}

// TestPER0013P65Latest 两位负责人同时保存，冲突一方必须重读到胜者的整版设置。
func TestPER0013P65Latest(t *testing.T) {
	l := newFieldLab13(t)
	q := salaryChange13(t, l)
	other := form13(t, l.checker, 4002)
	matrixCells13(other, "storeView")["exitReason"] = "read"
	preview13(t, l.checker, other)
	srv := httptest.NewServer(l.http)
	defer srv.Close()
	// 两名自然人基于相同旧版同时送出不同更改。
	codes := make(chan int, 1)
	go func() { code, _ := personnelPost(srv, l.reader.token, fieldsPath13+"save", q); codes <- code }()
	code, _ := personnelPost(srv, l.checker.token, fieldsPath13+"save", other)
	pair := []int{<-codes, code}
	require.ElementsMatch(t, []int{200, 409}, pair)
	if pair[0] == 200 {
		l.checkLoser13(t, l.checker, q)
	} else {
		l.checkLoser13(t, l.reader, other)
	}
}

// checkLoser13 避免只查响应码，胜者配置必须与公司版本和数据库记录一致。
func (l *fieldLab13) checkLoser13(t *testing.T, loser *fixture, winner object) {
	t.Helper()
	got := form13(t, loser, 4002)
	require.Equal(t, "1", got["companyVersion"])
	require.Equal(t, "1", got["storeVersion"])
	require.Equal(t, winner["data"], got["data"])
	ctx, db := viewer.NewSystemViewerContext(t.Context()), l.db.Client
	require.Equal(t, 2, db.HcmPerFieldPolicy.Query().CountX(ctx))
	require.Equal(t, 2, db.HcmEvent.Query().Where(hcmevent.EventCode("PER_FIELDS_SAVE")).CountX(ctx))
	l.verifySalary13(t, matrixCells13(winner, "storeView")["salary"] == "read")
}

// TestPER0013P77Disabled 负责人全部停用后非默认设置保留，管理员不能代改或读取名册。
func TestPER0013P77Disabled(t *testing.T) {
	l := newFieldLab13(t)
	q := salaryChange13(t, l)
	l.reader.call(t, fieldsPath13+"save", q, 200)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), l.db.Client
	// 从两人实际任期取账号，依次走平台停用，不借用管理员办理权限。
	for _, id := range l.ids {
		member := db.Membership.GetX(ctx, id)
		editorAction(t, l.fixture, float64(*member.UserID), "DISABLE")
	}
	list := l.call(t, fieldsPath13+"stewards/read", object{"companyKey": "A"}, 200)
	require.Equal(t, true, list["needsBackup"])
	require.Empty(t, list["memberIds"])
	l.verifySalary13(t, true)
	// 仍持有旧确认请求也不能以管理员或停用账号写入。
	l.call(t, fieldsPath13+"save", q, 403)
	l.reader.call(t, fieldsPath13+"save", q, 401)
	l.checker.call(t, fieldsPath13+"save", q, 401)
	require.Equal(t, 2, db.HcmPerFieldPolicy.Query().CountX(ctx))
	require.Equal(t, 2, db.HcmPerStewardship.Query().CountX(ctx))
	denyRoster(t, l.fixture, object{"day": "2026-12-24"})
}
