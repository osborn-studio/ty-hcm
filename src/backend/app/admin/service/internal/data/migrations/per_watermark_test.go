// 除人员主键外，恢复还要保留永久号序列、账号归属和授权事实。
package migrations

import (
	"encoding/json"
	"github.com/lib/pq"
	"strings"
	"testing"
)

// TestPER0003AccountWatermark 企业账号绑定变化不能被号码水位或人事人数遮蔽。
func TestPER0003AccountWatermark(t *testing.T) {
	db := orgDB(t)
	seedPERCounter(t, db)
	mustExec(t, db, "INSERT INTO sys_users(id,tenant_id,username) VALUES(1,1,'fixture1'),(2,2,'fixture2')")
	before, err := CapturePER(t.Context(), db)
	checkOK(t, err)
	data, err := json.Marshal(before.Tenants[0])
	checkOK(t, err)
	// 永久号不能由当前最大人员主键推测。
	if !strings.Contains(string(data), `"NextNumber":7`) {
		t.Error("永久号下一序号未登记")
	}
	mustExec(t, db, "UPDATE hcm_person_binding SET ended_at='2027-01-01',version=version+1 WHERE id=1")
	after, err := CapturePER(t.Context(), db)
	checkOK(t, err)
	if delta := PERDrift(before, after); len(delta) != 1 || delta[0] != 1 {
		t.Error("绑定变化未按企业定位")
	}
}

// TestPER0003UnlistedWriter 模拟部署遗漏了一名能在当前模式建对象的登录者。
func TestPER0003UnlistedWriter(t *testing.T) {
	lab := fenceLabDB(t)
	retired := lab.noLoginRole(t)
	other := lab.loginRole(t)
	var installer string
	checkOK(t, lab.admin.QueryRowContext(t.Context(), "select session_user").Scan(&installer))
	f := PERFence{Installer: installer, Retired: []string{retired}, Version: "0010", Frozen: true}
	mustExec(t, lab.admin, "GRANT CREATE ON SCHEMA "+pq.QuoteIdentifier(lab.schema)+" TO "+pq.QuoteIdentifier(other.name))
	defer mustExec(t, lab.admin, "REVOKE CREATE ON SCHEMA "+pq.QuoteIdentifier(lab.schema)+" FROM "+pq.QuoteIdentifier(other.name))
	if VerifyPERFence(t.Context(), lab.admin, f) == nil {
		t.Fatal("漏列的写者仍可登录")
	}
}
