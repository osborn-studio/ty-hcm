// 接手候选沿用真实人员目录。给不同角色可辨姓名，仅在专门反例加入重复姓名。
package server_test

import (
	"os"
	"slices"
	"testing"
	"time"

	grant "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
)

// roundOwner 普通验收不改变角色设置。
func roundOwner() bool {
	switch roundMode() {
	case "handover", "draft-only", "depart", "ambiguous", "move-owner", "exit-owner":
		return true
	}
	return false
}

// roundAgent 使用账号目录公开的姓名字段，绝不以内部成员号作为页面区分依据。
func roundAgent(t *testing.T, x *formal0037, key string, permissions ...string) *fixture {
	if !roundOwner() {
		return reviewAgent28(t, x, key, permissions...)
	}
	names := map[string]string{"lead": "合成指派人", "next": "合成接手人", "second": "合成复审人", "store": "合成店长", "twin1": "合成重名人", "twin2": "合成重名人"}
	registerPerson(t, key)
	in := editorInput(t, x.fixture)
	fields := in["directory"].(object)["data"].(object)
	fields["username"], fields["realname"], in["personKey"] = "reviewer_"+key, names[key], key
	// 一人办不成开户并对应，先开户再按核对通过的写入函数对上人员。
	id := hireLinked(t, x.fixture, in)
	for _, action := range permissions {
		perDirect(t, x.fixture, id, action)
	}
	// 与普通原始账号一样经真实登录取得服务资格。
	login := object{"username": fields["username"], "password": fields["password"], "grant_type": "password"}
	actor := perLoginHTTP(t, x.fixture, login)
	actor.http = x.reader.http
	return actor
}

// roundOwners 同店重名反例保留一名可辨候选作正向对照。
func roundOwners(t *testing.T, x *formal0037) {
	acts := []string{"entry", "verify", "handle", "execute", "upload", "proxyFill"}
	roundAgent(t, x, "lead", append(acts, "takeover")...)
	roundAgent(t, x, "next", acts...)
	if roundMode() == "ambiguous" {
		roundAgent(t, x, "twin1", acts...)
		roundAgent(t, x, "twin2", acts...)
	}
}

// roundOwnerCatalog 仅为指定业务补齐对应的接手或当面核对资格，不重复发布同一项。
func roundOwnerCatalog(rows []object) []object {
	// 当面核对要单独授权，到岗确认权不能代替。
	if roundMode() == "witness" {
		return witnessCatalog0036(rows)
	}
	if !roundOwner() {
		return rows
	}
	if roundMode() == "draft-only" {
		return handoverCatalog16(rows)
	}
	if roundMode() != "move-owner" && roundMode() != "exit-owner" {
		// 使用后端改期测试的同一目录，明确允许草稿和已审批两种状态。
		return arrivalTakeoverCatalog41(rows)
	}
	action := "term_takeover"
	if roundMode() == "exit-owner" {
		action = "exit_takeover"
	}
	for _, item := range rows {
		if item["action"] == action {
			return rows
		}
	}
	// 与 revisions46 相同的字段集和核准节点。
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
	profile := object{"fields": fields, "node": "takeover", "flow": "confirm", "states": []string{"DRAFT"}}
	return moveCatalogAdd(rows, rows[0]["objects"].([]object), action, profile)
}

// roundOfficer 按事项分别获得核准，接手仅针对一店。
func roundOfficer(t *testing.T, a *formalMove7) {
	if roundMode() == "move-right" || roundMode() == "exit-right" {
		roundApproval = a
	}
	choices := map[string][]string{"move-owner": {"regularize", "term_takeover", "entry", "relation_change"}, "exit-owner": {"exit", "exit_takeover", "entry"}}
	for _, action := range choices[roundMode()] {
		a.grant7(t, a.officer, action, "a")
	}
}

// roundDepart 原单退回再结束原工作，按原绑定撤销单独的业务资格，不能替换单据经办人。
func roundDepart(t *testing.T, x *formal0037) {
	kind, action := "MOVE", "regularize"
	if roundMode() == "exit-owner" {
		kind, action = "EXIT", "exit"
	}
	db, ctx := x.db.Client, x.ctx
	d := db.HcmPerDocket.Query().Where(docket.Kind(kind), docket.OwnerMember(int64(x.maker.User.MembershipID))).OnlyX(ctx)
	owner := db.HcmPersonBinding.GetX(ctx, d.OwnerBindingID)
	g := db.HcmDirectGrant.Query().Where(grant.ActionCode(action), grant.UserID(owner.UserID), grant.RevokedAtIsNil()).OnlyX(ctx)
	request := directRequest(t, x.fixture, float64(g.UserID), "REVOKE")
	request["recordId"], request["recordVersion"] = g.ID, g.Version
	directCommit(t, x.fixture, request)
	// 人事任务仍须在页面由新经办接手。
	old := db.HcmRevision.GetX(ctx, d.RevisionID)
	person := db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(x.book.ID).SetRevisionID(old.ID).SetPersonKey(owner.PersonKey).
		SetPersonNo("old01").SetDisplayName("合成前任经办").SetProofRef("verified").SetState("ACTIVE").SaveX(ctx)
	sample := &registeredExecution{takeoverSample: &takeoverSample{approvalEnv: x.approvalEnv, before: old}}
	day, err := time.Parse(time.DateOnly, x.day)
	ensure(t, err)
	sample.endedJob16(t, person.ID, day.AddDate(0, 0, -1))
}

// roundApproval 只保存原审批范围与确认人，不更改目标成员绑定。
var roundApproval *formalMove7

// roundRegrant 停用应已终止原授权。启用后由正式批准件重新授予所需动作。
func roundRegrant(t *testing.T, x *formal0037) {
	a := roundApproval
	if a == nil {
		t.Fatal("无原确认人")
	}
	x.token = e2eLogin(t, x.fixture, "operator", os.Getenv("PER_PASSWORD"))
	switch roundMode() {
	case "move-right":
		for _, scope := range []string{"a", "b", "org-co1", "org-co2"} {
			a.grant7(t, a.officer, "transfer_execute", scope)
		}
	case "exit-right":
		a.grant7(t, a.officer, "confirm_exit", "a")
	default:
		t.Fatal("该分组不能重授确认权")
	}
	roundApproval = nil
}

// TestBrowserRoundCatalog 验证状态资格不会串组，也不重复登记异动或离职接手。
func TestBrowserRoundCatalog(t *testing.T) {
	for _, sample := range []struct {
		mode, action string
		approved     bool
	}{
		{"draft-only", "takeover", false}, {"handover", "takeover", true}, {"ambiguous", "takeover", true},
		{"move-owner", "term_takeover", false}, {"exit-owner", "exit_takeover", false},
	} {
		t.Run(sample.mode, func(t *testing.T) {
			t.Setenv("PER_ROUND", sample.mode)
			if sample.mode == "move-owner" || sample.mode == "exit-owner" {
				t.Setenv("PER_LIFECYCLE", "1")
			}
			if sample.mode == "move-owner" {
				t.Setenv("PER_MOVE_MATRIX", "1")
			}
			if sample.mode == "exit-owner" {
				t.Setenv("PER_EXIT", "1")
			}
			roundCheckCatalog(t, sample.action, sample.approved)
		})
	}
}

// roundCheckCatalog 使用正式组合后的动作目录，不能只测局部扩展。
func roundCheckCatalog(t *testing.T, action string, approved bool) {
	entry := object{"id": "per.entry", "action": "entry", "objects": []object{{"id": "a"}, {"id": "b"}}, "profile": object{"fields": object{}}}
	count := 0
	for _, item := range browserCatalog(formalCatalog0037([]object{entry})) {
		if item["action"] != action {
			continue
		}
		count++
		states := item["profile"].(object)["states"].([]string)
		if !slices.Contains(states, "DRAFT") || slices.Contains(states, "APPROVED") != approved {
			t.Errorf("不符合本组的接手资格 %v", states)
		}
	}
	if count != 1 {
		t.Errorf("接手资格出现 %d 次", count)
	}
}
