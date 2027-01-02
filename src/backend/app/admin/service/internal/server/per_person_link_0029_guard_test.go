// 绕过核对的几种办法都要拦住：合并过的档案、看不到的门店、变过的名单、办成后重试。入职自动关联不受影响。
package server_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPERPersonLinkActivation T18：新员工激活时由系统直接对上本人档案，不产生申请，也不会被旧入口的收口拦住。
func TestPERPersonLinkActivation(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	ctx, db := viewer.NewSystemViewerContext(t.Context()), e.x.db.Client
	row := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(e.userID))).OnlyX(ctx)
	require.Nil(t, row.EndedAt)
	require.NotContains(t, row.EvidenceRef, "person-link")
	// 全程没有对应申请，本人已能登录填写自己的入职单。
	require.Zero(t, db.HcmCommand.Query().Where(hcmcommand.ActionCodeHasPrefix("PERSON_LINK_")).CountX(ctx))
	e2eCheckEntry(t, e.x.fixture, &e)
	// 自动对上之后要换人，仍须两人核对。
	in := actionInput(detail(t, e.x.fixture, object{"id": float64(e.userID)}), "REBIND")
	in["personKey"] = "m1"
	linkDenied(t, e.x.fixture, previewPath, in, "409 ACCOUNT_LINK_REVIEW")
	require.Equal(t, 1, db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(e.userID))).CountX(ctx))
}

// TestPERPersonLinkMergedFile T2、T8：员工以合并前的旧档对上过账号，保留的档案也算已对应，不能再给另一个账号。
func TestPERPersonLinkMergedFile(t *testing.T) {
	e := newLinkEnv(t)
	keep := e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	gone := e.hire(t, linkStaff{name: "合成甲", no: "0102", store: 4001, from: -30})
	id, _ := e.account(t, "worker_a", "合成甲")
	link := e.submit(t, id, "0101")
	seen := e.decide(t, e.second, link)
	old, _ := e.account(t, "worker_old", "合成甲")
	linkPerson(t, e.fixture, old, e.staffKey(t, gone))
	e.db.Client.HcmPerPerson.UpdateOneID(gone).SetState("MERGED").SetCanonicalID(keep).ExecX(viewer.NewSystemViewerContext(t.Context()))
	// 候选、通过和重新提交用同一个判断。
	staff := one(t, e.fixture, "0101")
	require.Equal(t, []any{false, "LINKED"}, []any{staff["selectable"], staff["blocked"]})
	linkDenied(t, e.second, linkPath+"/approve", seen, "409 PERSON_LINK_TAKEN")
	e.second.call(t, linkPath+"/return", object{"id": link, "reason": "已有账号"}, 200)
	linkDenied(t, e.fixture, linkPath+"/submit", e.request(t, id, staff), "409 PERSON_LINK_TAKEN")
	require.Empty(t, e.bindings(t, id))
}

// TestPERPersonLinkOtherStore T1、T9：核对人看不到员工所在的门店时，不显示任何员工资料，也不能通过，但可以退回。
func TestPERPersonLinkOtherStore(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "合成乙", no: "0201", store: 4002, from: -30})
	rows, total := find(t, e.fixture, object{"query": "0201"})
	require.Equal(t, []any{0, "0"}, []any{len(rows), total})
	// 首任管理员另外得到二店的花名册，第二位仍只有一店。
	q := directRequest(t, e.second, float64(e.ids[0]), "GRANT")
	q["itemId"], q["objectId"] = "per.roster", "b"
	grantDocument(t, directApproval(t, e.second, q))
	directCommit(t, e.second, q)
	id, _ := e.account(t, "worker_b", "合成乙")
	link := e.submit(t, id, "0201")
	row := e.open(t, e.second)[0]
	require.Equal(t, []any{nil, false, true, "PERSON_LINK_PERSON"}, []any{row["employee"], row["canApprove"], row["canReturn"], row["blocked"]})
	require.NotContains(t, flat(t, row), "0201")
	linkDenied(t, e.second, linkPath+"/approve", object{"id": link, "revision": row["revision"]}, "409 PERSON_LINK_PERSON")
	// 拿首任管理员的选择凭据也提交不了。
	in := e.request(t, id, one(t, e.fixture, "0201"))
	e.second.call(t, linkPath+"/return", object{"id": link, "reason": "不是本店员工"}, 200)
	linkDenied(t, e.second, linkPath+"/submit", in, "409 PERSON_LINK_PERSON")
	require.Empty(t, e.bindings(t, id))
}

// editPeople 在当前核准名单上修改后重新发布。
func editPeople(t *testing.T, change func([]object) []object) {
	t.Helper()
	const key = "PLAT_VERIFIED_PEOPLE_FILE"
	raw, err := os.ReadFile(os.Getenv(key))
	require.NoError(t, err)
	var rows []object
	require.NoError(t, json.Unmarshal(raw, &rows))
	raw, err = json.Marshal(change(rows))
	require.NoError(t, err)
	// 每次发布都用新的隔离文件。
	file := filepath.Join(t.TempDir(), "people.json")
	require.NoError(t, os.WriteFile(file, raw, 0o600))
	t.Setenv(key, file)
}

// TestPERPersonLinkListChanged T8、T14：提交后核准名单改了姓名要重新看过，人被移出名单就不能通过。
func TestPERPersonLinkListChanged(t *testing.T) {
	e := newLinkEnv(t)
	registerPerson(t, "paper-1")
	picked, _ := find(t, e.fixture, object{"source": "LIST", "query": "合成原人员"})
	id, _ := e.account(t, "worker_a", "合成原人员")
	in := e.request(t, id, picked[0])
	in["source"] = "LIST"
	link := e.call(t, linkPath+"/submit", in, 200)["id"]
	seen, before := e.decide(t, e.second, link), e.state(t)
	// 换了姓名的人要重新核对，不能沿用旧页面。
	editPeople(t, func(rows []object) []object {
		rows[len(rows)-1]["name"] = "合成改名人员"
		return rows
	})
	linkDenied(t, e.second, linkPath+"/approve", seen, "409 PERSON_LINK_CONFLICT")
	linkDenied(t, e.second, linkPath+"/approve", e.decide(t, e.second, link), "409 PERSON_LINK_NAME")
	editPeople(t, func(rows []object) []object { return rows[:len(rows)-1] })
	linkDenied(t, e.second, linkPath+"/approve", seen, "409 PERSON_LINK_PERSON")
	require.Equal(t, before, e.state(t))
}

// TestPERPersonLinkOldReplay T15：收口前已经办成的关联重试时返回原结果，不会再办一次，也不会改成拒绝。
func TestPERPersonLinkOldReplay(t *testing.T) {
	f := personnelFixture(t, linkItems)
	e := &linkEnv{fixture: f}
	catalog(t, f, "link")
	id, _ := e.account(t, "second_admin", "第二管理员")
	registerManager(t, id, "m2")
	in := actionInput(detail(t, f, object{"id": float64(id)}), "BIND")
	in["personKey"] = "m2"
	done := confirmInput(t, f, in)
	first := f.call(t, changePath, done, 200)
	// 同样的新请求现在要核对，原请求仍返回原结果。
	again := actionInput(detail(t, f, object{"id": float64(id)}), "REBIND")
	again["personKey"] = "m1"
	linkDenied(t, f, previewPath, again, "409 ACCOUNT_LINK_REVIEW")
	require.Equal(t, first, f.call(t, changePath, done, 200))
	require.Len(t, e.bindings(t, id), 1)
}

// TestPERPersonLinkTwoAccounts T6：提交人用自己的另一个管理员账号核对，按自然人识别，通过和退回都拒绝。
func TestPERPersonLinkTwoAccounts(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	id, _ := e.account(t, "worker_a", "合成甲")
	link := e.submit(t, id, "0101")
	// 第二个账号改为登记成提交人本人，账号和登录都没有变化。
	editCatalog(t, func(c object) {
		for _, m := range c["managers"].([]any) {
			if fmt.Sprint(m.(object)["userId"]) == fmt.Sprint(e.ids[1]) {
				m.(object)["personKey"] = "m1"
			}
		}
	})
	before := e.state(t)
	// 登记与已经对上的人不同，按身份不明处理，同样不能核对。
	row := e.open(t, e.second)[0]
	require.Equal(t, []any{false, false, "PERSON_LINK_SAME_PERSON"}, []any{row["canApprove"], row["canReturn"], row["blocked"]})
	linkDenied(t, e.second, linkPath+"/approve", object{"id": link, "revision": row["revision"]}, "403 PERSON_LINK_SAME_PERSON")
	linkDenied(t, e.second, linkPath+"/return", object{"id": link, "reason": "自己退回"}, "403 PERSON_LINK_SAME_PERSON")
	require.Equal(t, before, e.state(t))
}

// TestPERPersonLinkOldRef T3：提交人的账号身份变过以后，之前选中的凭据作废，重新登录选一次才能提交。
func TestPERPersonLinkOldRef(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	id, _ := e.account(t, "worker_a", "合成甲")
	old := e.request(t, id, one(t, e.fixture, "0101"))
	// 与停用、换人时一样推进身份版本，花名册授权不受影响。
	e.db.Client.HcmAccountEpoch.UpdateOneID(int64(e.ids[0])).AddVersion(1).ExecX(viewer.NewSystemViewerContext(t.Context()))
	linkDenied(t, e.fixture, linkPath+"/submit", old, "401 SESSION_INVALID")
	again := directLogin(t, e.fixture, e.login)
	linkDenied(t, again, linkPath+"/submit", old, "409 PERSON_LINK_PERSON")
	old["ref"] = one(t, again, "0101")["ref"]
	again.call(t, linkPath+"/submit", old, 200)
}
