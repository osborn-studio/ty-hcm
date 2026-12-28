// 领取过期后旧版本不能取图、采纳，可重新领取当前版本。
package data

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0022ExpiredLease 到期重新领取后旧版本失效。
func TestPER0022ExpiredLease(t *testing.T) {
	f := setup22(t)
	l := f.claim(t)
	f.repo.Store.DB.HcmPerRecognition.UpdateOneID(l.ID).SetLeaseUntil(time.Now().UTC().Add(-time.Minute)).ExecX(f.ctx)
	if _, err := f.repo.Photo(f.ctx, l); err == nil {
		t.Fatal("领取过期仍能取图")
	}
	if _, err := f.repo.Finish(f.ctx, l, per.Observation{}); err == nil {
		t.Fatal("领取过期仍写回")
	}
	// 重新领取必须换代。
	next := f.claim(t)
	if next.Version <= l.Version {
		t.Fatal("未更新领取版本")
	}
}
