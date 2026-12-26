// 从现有模板采用入口核实择期过滤，避免未核准版本进入旧读路径。
package migrations

import (
	"crypto/sha256"
	"fmt"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0009PolicyRead 在完全相同的核准摘要和作用域下，只改变版本状态。
func TestPER0009PolicyRead(t *testing.T) {
	db := orgDB(t)
	mustExec(t, db, "INSERT INTO hcm_tenant_guard(tenant_id) VALUES(1) ON CONFLICT DO NOTHING")
	const spec = `{"bookId":"1","mapping":"m","mode":"mode","source":"file","store":"store","tab":"tab","template":"template"}`
	const rows = `INSERT INTO hcm_per_policy(tenant_id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from,state)
 SELECT $1,$2,state,1,$3,$4,$5,$6,state FROM unnest(ARRAY['LEGACY','CONFIRMED','REQUESTED','DECLINED','VOIDED']) state`
	checkOK(t, execPER0004(t, db, rows, 1, "TEMPLATE", spec, "template-ref", fmt.Sprintf("%x", sha256.Sum256([]byte(spec))), "2028-01-01"))
	// 完整的历史证据只在兼容读取中保留。
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	checkTemplate9(t, client, "LEGACY", true)
	checkTemplate9(t, client, "CONFIRMED", true)
	checkTemplate9(t, client, "REQUESTED", false)
	checkTemplate9(t, client, "DECLINED", false)
	checkTemplate9(t, client, "VOIDED", false)
}

// checkTemplate9 调用真实模板来源判定，不能把 SQL 错误当成拒绝。
func checkTemplate9(t *testing.T, c *ent.Client, key string, allowed bool) {
	t.Helper()
	q := perstore.Lookup{Tenant: 1, Book: 1, Key: key, Day: time.Date(2028, 1, 2, 0, 0, 0, 0, time.UTC)}
	spec := perstore.ImportPolicy{Book: "1", Mapping: "m", Mode: "mode", Source: "file", Store: "store", Tab: "tab", Template: "template"}
	sign, err := q.ImportRule(t.Context(), c, spec)
	checkOK(t, err)
	if (sign != "") != allowed {
		t.Errorf("模板版本 %s 的择期结果不符", key)
	}
}
