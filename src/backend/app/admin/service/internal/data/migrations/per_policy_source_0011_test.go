// 兼容期原件回查必须和已切换库的新采用分开验证。
package migrations

import (
	"crypto/sha256"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0011LegacyImport 旧模板不能签发新批，原批以签认摘要仍能回查。
func TestPER0011LegacyImport(t *testing.T) {
	o := setup11(t)
	raw := `{"bookId":"1","mapping":"M","mode":"SHEET","source":"S","store":"12","tab":"A","template":"T"}`
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
	tx := recoveryTx9(t, o.db)
	seatWrite9(t, tx, `INSERT INTO hcm_per_policy(tenant_id,id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from,state)
 VALUES(1,92,'TEMPLATE','old',3,$1,'source',$2,'2028-01-01','LEGACY')`, raw, sum)
	checkOK(t, tx.Commit())
	// 冻结签名包含原号、修订、核准来源和规范化摘要。
	old := fmt.Sprintf("%x", sha256.Sum256([]byte("92/3/source/"+sum)))
	q := perstore.Lookup{Tenant: 1, Book: 1, Store: "12", Day: time.Date(2028, 1, 2, 0, 0, 0, 0, time.UTC), Key: "old"}
	checkSigned11(t, o, q, old)
	v, err := q.ImportRule(o.ctx, o.client, perstore.ImportPolicy{Book: "1", Store: "12", Mapping: "M", Mode: "SHEET", Source: "S", Tab: "A", Template: "T"})
	checkOK(t, err)
	if v != "" {
		t.Fatal("旧模板被当作已核版供新写")
	}
}

// checkSigned11 仅原模板签名回查成功，错误摘要与无摘要不能回查。
func checkSigned11(t *testing.T, o office11, q perstore.Lookup, old string) {
	t.Helper()
	for _, sig := range []string{old, "", old + "0"} {
		ok, err := q.CurrentImportRule(o.ctx, o.client, sig)
		checkOK(t, err)
		if ok != (sig == old) {
			t.Fatal("原签认范围被替换")
		}
	}
}

// TestPER0011IssueAfterChange 已核版本尚在有效期，组织预约使当日失效后新发单必须停止。
func TestPER0011IssueAfterChange(t *testing.T) {
	o := setup11(t)
	d := o.draft11(t, template11(1))
	checkOK(t, o.decide11(t, 2, d))
	q := perstore.PolicyRead{Kind: d.Kind, Key: d.Key}
	o.read11(t, q, d.ID)
	mustExec(t, o.db, `UPDATE hcm_book_org SET valid_until='2028-01-02 00:00Z' WHERE tenant_id=1 AND org_id=12`)
	o.read11(t, q, 0)
	o.read11(t, perstore.PolicyRead{Kind: d.Kind, Key: d.Key, ID: d.ID, Revision: d.Revision, Digest: d.Digest}, d.ID)
}
