// 账号输入拒绝跨动作夹带参数。核准目录按企业与账套隔离。
package accounts

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/roles"
)

// TestActionFields 区分首次新建、带版本的变更与核准人员的操作。
func TestActionFields(t *testing.T) {
	c := Change{Action: "CREATE", Username: "login", Realname: "甲", RequestKey: rand.Text(), Reason: "开户"}
	if !c.valid(true) || c.valid(false) {
		t.Fatal("新建口令要求错误")
	}
	c.Action = "DISABLE"
	c.ID, c.ExpectedVersion = 8, 1
	if c.valid(false) {
		t.Fatal("停用夹带开户字段")
	}
	c.Username, c.Realname = "", ""
	if !c.valid(false) || c.valid(true) {
		t.Fatal("停用校验错误")
	}
	checkRebind(t, c)
}

// checkRebind 验证关联证据必填与原因长度。
func checkRebind(t *testing.T, c Change) {
	c.Action = "REBIND"
	if c.valid(false) {
		t.Fatal("缺少人员")
	}
	c.PersonKey = "verified"
	if !c.valid(false) {
		t.Fatal("有效换绑被拒")
	}
	c.Reason = strings.Repeat("人", 501)
	if c.valid(false) {
		t.Fatal("原因超限")
	}
}

// TestApprovedPeople 核准人稳定键不能通过同名和跨范围匹配。
func TestApprovedPeople(t *testing.T) {
	a := roles.Actor{TenantID: 7, BookID: 9}
	t.Setenv("PLAT_VERIFIED_PEOPLE_FILE", "")
	if ps, err := approved(a); err != nil || len(ps) != 0 {
		t.Fatal("缺目录不得提供候选")
	}
	row := `{"tenantId":7,"bookId":"9","personKey":"p1","name":"同名","evidenceRef":"ref"}`
	other := strings.Replace(row, `"9"`, `"10"`, 1)
	putPeople(t, "["+row+","+other+","+strings.Replace(row, "p1", "p2", 1)+"]")
	ps, err := approved(a)
	if err != nil || len(ps) != 2 || ps[1].PersonKey != "p2" {
		t.Fatal("范围或同名处理错误", err)
	}
	for _, data := range []string{"[" + row + "," + row + "]", "[" + row + "]{}", "[{}]", "null", "[" + strings.Replace(row, "ref", "", 1) + "]"} {
		putPeople(t, data)
		if _, err := approved(a); err != ErrDirectory {
			t.Fatal("接纳了损坏或冲突的核准记录")
		}
	}
}

// putPeople 仅提供临时合成证据。
func putPeople(t *testing.T, data string) {
	file := filepath.Join(t.TempDir(), "people.json")
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLAT_VERIFIED_PEOPLE_FILE", file)
}

// TestRequestKey 受理键必须能写入数据库，预览时即拒绝无效字符。
func TestRequestKey(t *testing.T) {
	c := Change{Action: "DISABLE", ID: 1, ExpectedVersion: 1, Reason: "操作"}
	for _, bad := range []string{"", "请求1", "a b", strings.Repeat("k", 129)} {
		c.RequestKey = bad
		if c.valid(false) {
			t.Fatal("受理键不能落盘")
		}
	}
}
