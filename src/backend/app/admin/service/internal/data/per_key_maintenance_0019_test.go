// 密钥维护的正式任务来源和待重封计数只读企业真实存量。
package data

import (
	"testing"
)

// TestPER0019PendingCounts 按企业、用途和旧钥版本列出待重封及阻断类别。
func TestPER0019PendingCounts(t *testing.T) {
	ctx, old, cur := editions19(t)
	write19(t, ctx, old, []byte("synthetic-pending"))
	blocked, err := cur.PendingCounts(ctx, KeyEdition{Tenant: 1, Item: "ID", Version: 1})
	if err != nil || blocked.Inline != 1 || blocked.Objects != 0 || blocked.NoSuccessor != 1 {
		t.Fatalf("待重封计数错误：%+v %v", blocked, err)
	}
	// 其他企业、用途或无旧版均按无待处理返回，不借用本企业存量。
	if other, err := cur.PendingCounts(ctx, KeyEdition{Tenant: 1, Item: "CARD", Version: 1}); err != nil || other.Inline != 0 {
		t.Fatal("混入其他用途", other, err)
	}
	if _, err := cur.PendingCounts(ctx, KeyEdition{Tenant: 2, Item: "ID", Version: 1}); err == nil {
		t.Fatal("未登记企业仍计数")
	}
}

// TestPER0019RegisteredRetire 正式提供方只取本企业、本用途、本版本登记的退钥任务。
func TestPER0019RegisteredRetire(t *testing.T) {
	ctx, _, r := editions19(t)
	edition := KeyEdition{Tenant: 1, Item: "ID", Version: 1}
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	job, err := RegisteredRetire(ctx, tx, edition)
	// 任务引用由企业、处理方前缀和效果键共同确定。
	if err != nil || job == nil || job.EffectKey != "ID/1" || job.HandlerCode != "PER_TEST_MAINTAIN" {
		t.Fatalf("未取到登记任务：%v %+v", err, job)
	}
	// 缺任务、错版本和缺键均拒绝，不自行构造指令。
	if _, err = RegisteredRetire(ctx, tx, KeyEdition{Tenant: 1, Item: "ID", Version: 3}); err == nil {
		t.Fatal("错误版本仍取到任务")
	}
	if _, err = RegisteredRetire(ctx, tx, KeyEdition{Tenant: 1, Item: "CARD", Version: 1}); err == nil {
		t.Fatal("未登记用途仍取到任务")
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
}
