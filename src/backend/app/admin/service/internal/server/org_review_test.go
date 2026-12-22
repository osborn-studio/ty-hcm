// 已审批组织版本从服务端读取，同一事务复核原始编号、企业版本和独立批准人。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const orgPreview = "enterprise-org/preview"
const orgApply = "enterprise-org/apply"

// orgFixture 预设树复用开通产生的根及两个既有品牌，不重建一套主数据。
type orgFixture struct {
	*fixture        // 实际 HTTP 验收上下文
	source   object // 当前合成核准输入
	today    string // 企业今天
	tomorrow string // 下一当地日
}

// orgScenario 旧档案的历史范围明确由独立依据提供。
func orgScenario(t *testing.T) *orgFixture {
	t.Helper()
	f := templateFixture(t)
	zone, err := time.LoadLocation("Asia/Shanghai")
	ensure(t, err)
	local := time.Now().In(zone)
	base := []object{{"id": 1, "code": "ROOT", "kind": "GROUP"}, {"id": 2, "code": "A", "kind": "BRAND", "brand": "a"}, {"id": 3, "code": "B", "kind": "BRAND", "brand": "b"}}
	s := object{"tenantId": 1, "bookId": "1", "rootId": 1, "baseline": base, "baselineOn": local.AddDate(0, 0, -20).Format(time.DateOnly), "evidence": "合成组织档案核准", "reviewer": "independent"}
	x := &orgFixture{fixture: f, source: s, today: local.Format(time.DateOnly), tomorrow: local.AddDate(0, 0, 1).Format(time.DateOnly)}
	x.publish(t, x.create("测试门店", "A01"))
	return x
}

// create 批准的是完整的组织和日期，不能由管理员临时补上新上级。
func (x *orgFixture) create(name, code string) object {
	return object{"approvalId": rand.Text(), "action": "CREATE", "parentId": 2, "kind": "STORE", "brand": "a", "name": name, "code": code, "effectiveOn": x.today, "reason": "门店开业"}
}

// publish 测试中模拟独立审核源换版。
func (x *orgFixture) publish(t *testing.T, change object) {
	t.Helper()
	x.source["approvals"] = []object{{"applicant": "admin-verified", "approver": "independent", "evidence": "已复核", "change": change}}
	raw, err := json.Marshal([]object{x.source})
	ensure(t, err)
	file := filepath.Join(t.TempDir(), "organization.json")
	ensure(t, os.WriteFile(file, raw, 0600))
	t.Setenv("PLAT_ORG_APPROVAL_FILE", file)
}

// application 凭服务端当日可见的核准编号提交，不能透传组织字段。
func (x *orgFixture) application(t *testing.T) object {
	t.Helper()
	v := x.call(t, treeRoute, nil, 200)
	if v["managed"] != true || sizeOf(v["approvals"]) != 1 || v["today"] != x.today {
		t.Fatal("未读到本企业待办")
	}
	a := v["approvals"].([]any)[0].(object)
	return object{"approvalId": a["approvalId"], "guardVersion": v["guardVersion"], "requestKey": rand.Text()}
}

// open 首次写入基线与新门店，预演不持久化且重试不重复创建。
func (x *orgFixture) open(t *testing.T) any {
	t.Helper()
	request := x.application(t)
	x.call(t, orgApply, request, 409)
	review := x.call(t, orgPreview, request, 200)
	if review["scheduled"] != false || review["after"] != "合成集团 / 品牌甲 / 测试门店" {
		t.Fatal("拟建路径有误", review["after"])
	}
	onlyDirectoryRows(t, x.fixture, "org-units", 3)
	id := x.call(t, orgApply, request, 200)["id"]
	if x.call(t, orgApply, request, 200)["id"] != id {
		t.Fatal("重试重复开店")
	}
	onlyDirectoryRows(t, x.fixture, "org-units", 4)
	return id
}

// TestOrgHistoryPublication 未按组织核准件办理时原入口不可写，停用核准源也不能退回通用写入。
func TestOrgHistoryPublication(t *testing.T) {
	x := orgScenario(t)
	x.call(t, "org-units", object{"data": object{"name": "绕过", "code": "alt", "type": "COMPANY", "parentId": 1, "status": "ON"}, "requestKey": rand.Text()}, 409)
	id := x.open(t)
	row := memberEntry(t, x.fixture, "org-units", id)
	if row["parentId"] != float64(2) || row["name"] != "测试门店" {
		t.Fatal("Holo 树未更新")
	}
	t.Setenv("PLAT_ORG_APPROVAL_FILE", "")
	x.putDirectory(t, fmt.Sprint("org-units/", id), dirUpdate(row, "name", "任意改名"), 409)
}

// TestOrgHistoryFuture 预约调整不能改变当日组织，按日回读使用同一稳定编号。
func TestOrgHistoryFuture(t *testing.T) {
	x := orgScenario(t)
	id := x.open(t)
	x.move(t, id)
	now := x.find(t, id, x.today)
	next := x.find(t, id, x.tomorrow)
	if now["pathName"] != "合成集团 / 品牌甲 / 测试门店" || next["pathName"] != "合成集团 / 品牌乙 / 测试门店" {
		t.Fatal("路径跨期串用")
	}
	if now["until"] != x.tomorrow || next["from"] != x.tomorrow {
		t.Fatal("组织版本断档")
	}
	if memberEntry(t, x.fixture, "org-units", id)["parentId"] != float64(2) {
		t.Fatal("预约提前生效")
	}
}

// move 使用可见的原始门店标识指定真实接收品牌。
func (x *orgFixture) move(t *testing.T, id any) {
	t.Helper()
	c := x.create("测试门店", "A01")
	c["orgId"], c["action"], c["parentId"], c["brand"], c["effectiveOn"] = id, "MOVE", 3, "b", x.tomorrow
	x.source["facts"] = uxCheckedFacts()
	x.publish(t, c)
	in := x.application(t)
	if x.call(t, orgPreview, in, 200)["scheduled"] != true {
		t.Fatal("未提示预约")
	}
	if x.call(t, orgApply, in, 200)["id"] != id {
		t.Fatal("改隶更换门店标识")
	}
}

// find 核对当天版本，不以名称识别稳定编号。
func (x *orgFixture) find(t *testing.T, id any, day string) object {
	t.Helper()
	v := x.call(t, treeRoute+"?day="+day, nil, 200)
	for _, raw := range v["items"].([]any) {
		entry := raw.(object)
		if entry["node"].(object)["id"] == id {
			return entry
		}
	}
	t.Fatal("组织版本缺失")
	return nil
}

// TestOrgHistoryApproval 原审批被替换、上级不属于当前品牌均不得生成正式记录。
func TestOrgHistoryApproval(t *testing.T) {
	x := orgScenario(t)
	in := x.application(t)
	x.call(t, orgPreview, in, 200)
	changed := x.create("更改审批内容", "A01")
	changed["approvalId"] = in["approvalId"]
	x.publish(t, changed)
	x.call(t, orgApply, in, 409)
	changed["brand"] = "b"
	x.publish(t, changed)
	x.call(t, orgPreview, x.application(t), 409)
	onlyDirectoryRows(t, x.fixture, "org-units", 3)
}
