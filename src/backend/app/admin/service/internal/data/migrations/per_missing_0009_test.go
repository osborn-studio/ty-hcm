// 切换许可只证明冻结范围，不替代旧值逐企业对账。
package migrations

import (
	"reflect"
	"testing"
)

// TestPER0009MissingEvidence 许可与实际账面一致时，遗漏岗位和容量仍须阻断升级。
func TestPER0009MissingEvidence(t *testing.T) {
	db := perTimeline(t)
	p := signGuard9(t, db)
	oid := seatIndex6(t, db)
	create := func() error { t.Fatal("切换尝试建表"); return nil }
	if PreparePER(t.Context(), db, p, create) == nil {
		t.Fatal("缺岗位或编制依据仍获准切换")
	}
	// 所有原业务行和目录都须保持不变。
	if !reflect.DeepEqual(captureTrial8(t, db), p.Before) || seatIndex6(t, db) != oid {
		t.Fatal("拒绝后旧账不一致")
	}
}
