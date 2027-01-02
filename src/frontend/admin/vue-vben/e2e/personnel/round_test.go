// 事项 58 第二轮。只在一次性浏览器库打开指定前置，普通验收不增加任何授权。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	grant "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	use "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
)

// roundMode 所有开关均来自独立命令，不从浏览器接收人员或权限参数。
func roundMode() string { return os.Getenv("PER_ROUND") }

// roundOpening 使用刚才真实生效的甲公司工作和本人资料，不从用户名推算工号。
func roundOpening(t *testing.T, x *formal0037, job *ent.HcmPerEmployment) {
	switch roundMode() {
	case "legacy", "proof-only":
		removeProfiles60(t, x, job.PersonID, "ID")
	case "pair", "invalid":
		roundPair(t)
		if roundMode() == "invalid" {
			roundSame(t, x, job)
		}
	case "first", "second":
		roundSame(t, x, job)
		// 乙公司必须也有未消费的同一已核主体登记，不能把首次开户冲突误判为在办互斥。
		person := x.known0037(t, job.PersonID).person
		seedVerifiedSubject23(t, x, person.PersonKey, issueInput23{Key: "r2-" + rand.Text(), Company: "co2",
			Name: person.DisplayName, Login: x.person.Login, Position: "post2"})
	}
}

// roundSame 同一在职员工既是补缺对象又是第二雇主发单对象，错证件类别作反例。
func roundSame(t *testing.T, x *formal0037, job *ent.HcmPerEmployment) {
	link := x.db.Client.HcmPerStaffUse.Query().Where(use.EmploymentID(job.ID), use.Role("WORK")).OnlyX(x.ctx)
	owner := x.db.Client.HcmPerStaffOwner.GetX(x.ctx, link.OwnerID)
	p := x.person
	if x.known0037(t, job.PersonID).person.DisplayName != p.Name || p.Login != "joiner1" || owner.StaffNo != "ST00001" {
		t.Fatal("甲公司本人、已核绑定与原工号不一致")
	}
	row := missingRow60()
	row[0], row[1], row[2], row[3], row[4] = p.Name, p.Phone, "身份证", p.Identity, owner.StaffNo
	// 沿用 submitIssuedSupplement60 的历史日期和工资，避免误用启用日之后的新入职日。
	row[12], row[13] = p.Bank, p.Card
	roundSheet(t, "same", row)
	row[2] = "护照"
	roundSheet(t, "passport", row)
}

// roundPair 复现两位同名异证及负例，证件、卡、工号与现职样本分离。
func roundPair(t *testing.T) {
	a := openingNameRow60("合成双名员", "0101", "000000000101")
	b := openingNameRow60("合成双名员", "0102", "000000000102")
	a[13], b[13], b[1] = "000000000101", "000000000102", "13800000019"
	roundSheet(t, "pair", a, b)
	roundSheet(t, "duplicate", a, a)
	other := append([]string(nil), a...)
	other[4], other[5], other[8], other[13] = "0103", "co2", "post2", "000000000103"
	roundSheet(t, "mismatch", a, other)
}

// roundSheet 由正式模板生成，只在随服务清理的专属目录留存。
func roundSheet(t *testing.T, name string, rows ...[]string) {
	raw, err := base64.StdEncoding.DecodeString(supplementFile60(t, rows...))
	ensure(t, err)
	ensure(t, os.WriteFile(filepath.Join(os.TempDir(), name+".xlsx"), raw, 0600))
}

// roundAccounts 指派和接手必须是两个不同的已核准账号，显示名也必须可辨。
func roundAccounts(t *testing.T, x *formal0037, users []string) []string {
	switch roundMode() {
	case "handover", "draft-only", "depart", "ambiguous":
		users = append(users, "reviewer_lead", "reviewer_next")
	case "plan":
		officer := reviewAgent28(t, x, "arrival")
		a := employmentDate(t, x)
		for _, act := range []string{"entry", "execute", "handle"} {
			a.grant7(t, officer, act, "a")
		}
		users = append(users, "reviewer_arrival")
	case "actual", "returned", "withdrawn", "middle":
		// 没到入职日期时按实改期，查验人须另获到岗改期授权。
		perDirect(t, x.fixture, x.maker.User.UserID, "arrival")
	case "cut", "cut-return", "cut-withdraw":
		users = append(users, "joiner4")
	case "witness":
		perDirect(t, x.fixture, x.maker.User.UserID, "inPerson")
	}
	return users
}

// roundStore 门店到岗确认人默认只确认到岗。缩编组由门店申请改入职日期，另加到岗改期授权。
func roundStore() []string {
	acts := []string{"storeView", "execute", "entry"}
	if roundMode() == "reduce" {
		return append(acts, "arrival")
	}
	return acts
}

// employmentDate 以核准的账套日期授予有期限的门店操作。
func employmentDate(t *testing.T, x *formal0037) *formalMove7 {
	date, err := time.Parse(time.DateOnly, x.today0037())
	ensure(t, err)
	return &formalMove7{formal0037: x, entry: date}
}

// roundBeforeIssue 确保候选人在发单前已获批，清除组按原动作撤销短期直授再申请长期直授。
func roundBeforeIssue(t *testing.T, x *formal0037) {
	switch roundMode() {
	case "handover", "draft-only", "depart", "ambiguous":
		roundOwners(t, x)
	case "number-a", "number-b", "waiting-a", "waiting-b":
		roundNumbers(t, x)
	case "cancelled", "cancelled-late":
		roundRenew(t, x, "entry", "verify")
	case "plan":
		// 到岗日推到两天后，原经办到那时仍须有资格。
		roundRenew(t, x, "entry")
	}
}

// roundRenew 撤销经办的短期直授，按本组最晚观察日重新申请。
func roundRenew(t *testing.T, x *formal0037, actions ...string) {
	for _, action := range actions {
		g := x.db.Client.HcmDirectGrant.Query().Where(grant.ItemID("per."+action),
			grant.MembershipID(int64(x.maker.User.MembershipID)), grant.RevokedAtIsNil()).OnlyX(x.ctx)
		request := directRequest(t, x.fixture, float64(g.UserID), "REVOKE")
		request["recordId"], request["recordVersion"] = g.ID, g.Version
		directCommit(t, x.fixture, request)
		roundGrant(t, x, action)
	}
}

// roundNeedsTerm 过期测试仍须具备原导出与下载资格，不能让撤权掩盖真正的到期。
func roundNeedsTerm(action string) bool {
	if roundMode() == "export" {
		return action == "handle" || action == "export" || action == "export_download"
	}
	// 满六个月时仍由原经办从离职清单核对暂缓原因，名册和离职办理两项都要还有效。
	return (action == "handle" || action == "exit") && roundLong()
}

// roundGrant 按本组最晚观察日申请一店的限定时段，不自行更新已生效的授权。
func roundGrant(t *testing.T, x *formal0037, action string) {
	q := directRequest(t, x.fixture, x.maker.User.UserID, "GRANT")
	end := companyNow(t).AddDate(0, 7, 2)
	if roundMode() == "export" || roundMode() == "plan" {
		end = companyNow(t).AddDate(0, 0, 4)
	} else if roundMode() == "cancelled" || roundMode() == "cancelled-late" {
		end = companyNow(t).AddDate(0, 0, 33)
	}
	q["itemId"] = "per." + action
	q["until"], q["dateTo"] = end.UTC().Format(time.RFC3339), end.Format(time.DateOnly)
	grantDocument(t, directApproval(t, x.fixture, q))
	directCommit(t, x.fixture, q)
}
