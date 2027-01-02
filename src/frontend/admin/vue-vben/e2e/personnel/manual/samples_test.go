// 本机预览的五种补充样本。由 overlay.mjs 单独映射，自动用例不加载本文件，原有人数不变。
package server_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/per"
)

// manualPermit 一项直授。动作用授权检查实际认的名字，门店用授权目录里的对象。
type manualPermit struct {
	action string // 不带 per. 前缀的动作
	store  string // a 是一店，b 是二店
}

// manualActor 一个账号和它应有的全部人事授权。
type manualActor struct {
	login   string         // 登录名
	name    string         // 合成姓名
	person  string         // 账号对上的人员键
	permits []manualPermit // 没有人事权限时留空
}

// manualStaff 一名经正式启用入口建档的在职员工。
type manualStaff struct {
	name     string // 合成姓名
	staffNo  string // 原公司工号
	store    string // 门店编号
	position string // 岗位编号
	serial   int    // 证件、手机号和卡号共用的虚构序号
}

// manualSamples 先给两店各建一名在职员工，再逐个开户并核对权限。
func manualSamples(t *testing.T, x *formal0037) {
	// 只有本机预览打开这个开关，其他环境保持原有样本。
	if os.Getenv("PER_REPAIR") != "1" {
		return
	}
	manualRenew(t, x)
	x.day = x.today0037()
	first := manualEnroll(t, x, manualStaff{name: "合成在职员", staffNo: "0051", store: "4001", position: "post1", serial: 51})
	second := manualSecond(t, x, manualStaff{name: "合成二店员", staffNo: "0052", store: "4002", position: "post3", serial: 52})
	// 前两人只对上本人档案。店长只查看，到岗人只确认，双角色的两项分属两店。
	for _, a := range []manualActor{
		{login: "sample_employee", name: "合成在职员", person: first},
		{login: "sample_second", name: "合成二店员", person: second},
		{login: "sample_store", name: "合成纯店长", person: "sample_store", permits: []manualPermit{{"storeView", "a"}}},
		{login: "sample_arrival", name: "合成到岗员", person: "sample_arrival", permits: []manualPermit{{"execute", "a"}}},
		{login: "sample_dual", name: "合成双角色员", person: "sample_dual", permits: []manualPermit{{"storeView", "a"}, {"execute", "b"}}},
	} {
		manualOpen(t, x, a)
	}
	manualCards(t, x)
}

// manualCards 记下各单卡照的编号和版本，供越权测试直接试探。只有编号，没有照片和卡号。
func manualCards(t *testing.T, x *formal0037) {
	cards := map[string]object{}
	for _, d := range x.db.Client.HcmPerDocket.Query().AllX(x.ctx) {
		for _, f := range data.ReviewFiles(d) {
			if f.Category == "BANK_CARD" {
				cards[strconv.FormatInt(d.CaseID, 10)] = object{"assetId": strconv.FormatInt(f.ID, 10), "edition": strconv.FormatInt(f.Edition, 10)}
			}
		}
	}
	require.NotEmpty(t, cards)
	raw, err := json.Marshal(cards)
	ensure(t, err)
	ensure(t, os.WriteFile(filepath.Join(os.Getenv("PER_RUN"), "cards.json"), raw, 0600))
}

// manualRenew 原有账号统一换过口令，旧会话已失效，经办和核对人要重新登录。
func manualRenew(t *testing.T, x *formal0037) {
	for _, f := range []*fixture{x.reader, x.checker} {
		login := manualLogin(t, x, f.login["username"])
		f.login, f.token = login, perLoginHTTP(t, x.fixture, login).token
	}
	// 发布二店规则用的两个身份也换成新会话。
	x.maker, x.checkerHR = configActor11(t, x.reader), configActor11(t, x.checker)
}

// manualEnroll 经正式预检、提交和独立核对建档，返回人员键供开户绑定。
func manualEnroll(t *testing.T, x *formal0037, s manualStaff) string {
	known := (formalApplicant0037{Name: s.name}).applicant0037(s.serial)
	row := openingNameRow60(s.name, s.staffNo, known.Identity)
	row[1], row[2], row[12], row[13] = known.Phone, "居民身份证", known.Bank, known.Card
	// 部门沿用门店编号，与岗位规则一致。
	row[6], row[7], row[8] = s.store, s.store, s.position
	reviewSupplement60(t, x, submitSupplement60(t, x, supplementFile60(t, row)))
	// 经办人当天能在名册查到这一人，才算有在职工作。
	q := object{"day": x.day, "tab": "ACTIVE", "search": s.name}
	require.Len(t, x.reader.call(t, dailyPath61+"list", q, 200)["items"], 1)
	return x.db.Client.HcmPerPerson.Query().Where(hcmperperson.DisplayName(s.name)).OnlyX(x.ctx).PersonKey
}

// manualSecond 临时借给原经办和核对人二店权限，建档后全部撤回，原账号权限不变。
func manualSecond(t *testing.T, x *formal0037, s manualStaff) string {
	maker, checker := x.maker.User.UserID, x.checkerHR.User.UserID
	loans := []struct {
		user   any    // 原账号编号
		action string // 临时动作
	}{{maker, per.ConfigLoad}, {maker, "enroll_submit"}, {checker, per.ConfigConfirm}, {checker, "enroll_check"}}
	receipts := make([]object, len(loans))
	for i, l := range loans {
		receipts[i] = manualPermission(t, x, l.user, manualPermit{l.action, "b"})
	}
	manualShop(t, x)
	person := manualEnroll(t, x, s)
	// 按授予回执逐项撤回，只留下历史记录。
	for i, l := range loans {
		q := directRequest(t, x.fixture, l.user, "REVOKE")
		q["recordId"], q["recordVersion"], q["reason"] = receipts[i]["id"], receipts[i]["version"], "二店样本已建档"
		directCommit(t, x.fixture, q)
	}
	return person
}

// manualShop 二店原来只有组织和岗位，补齐编制、核算责任、工资组和启用日。
func manualShop(t *testing.T, x *formal0037) {
	a := &formalMove7{formal0037: x}
	matrixPosition(t, a, 4002, "post3")
	duty := dutyBody44("co1")
	duty["worksite"] = "S2"
	a.publish7(t, 4002, "DUTY", duty)
	// 工资组与一店同名，责任和启用依据各自独立。
	a.publish7(t, 4002, "PAYROLL", object{"group": "pay2", "payor": "co1", "currency": "CNY", "unit": "MONTH", "responsibilityVersion": 1})
	a.publish7(t, 4002, "ENABLE", object{"employerKey": "co1", "enabledFrom": x.today0037()})
}

// manualPermission 按平台预览和确认流程直授一项，回执用于撤回。
func manualPermission(t *testing.T, x *formal0037, id any, p manualPermit) object {
	q := directRequest(t, x.fixture, id, "GRANT")
	q["itemId"], q["objectId"], q["reason"] = "per."+p.action, p.store, "虚构样本授权"
	grantDocument(t, directApproval(t, x.fixture, q))
	return directCommit(t, x.fixture, q)
}

// manualOpen 开户、授权后用独立登录核对，权限多一项或少一项都停止造数。
func manualOpen(t *testing.T, x *formal0037, a manualActor) {
	id := manualMember(t, x, a)
	for _, p := range a.permits {
		manualPermission(t, x, id, p)
	}
	f := perLoginHTTP(t, x.fixture, manualLogin(t, x, a.login))
	actor, err := x.auth.Resolve(x.ctx, f.token)
	ensure(t, err)
	// 有业务范围的人才有账套，任何样本都不是管理员。
	require.False(t, actor.Admin)
	require.Equal(t, len(a.permits) > 0, actor.BookID == x.book.ID)
	var found []manualPermit
	rows := x.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.UserID(int64(actor.UserID)), hcmdirectgrant.RevokedAtIsNil()).AllX(x.ctx)
	for _, row := range rows {
		found = append(found, manualPermit{strings.TrimPrefix(row.ItemID, "per."), row.ObjectID})
	}
	require.ElementsMatch(t, a.permits, found)
	// 没有授权的员工连人事能力都不能查询。
	if len(a.permits) == 0 {
		f.call(t, perCapabilitiesPath, nil, 403)
	}
}
