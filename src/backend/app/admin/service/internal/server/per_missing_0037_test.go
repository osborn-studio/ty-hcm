// 依赖未装配与证件不齐、当前审批人尚未核看是不同失败，不能作为无人可办静默跳过。
package server_test

import (
	"testing"

	kerr "github.com/go-kratos/kratos/v2/errors"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0037MissingMaterials 正式核看缺件时沿用原有拒绝，缺服务须明确告知暂不可用。
func TestPER0037MissingMaterials(t *testing.T) {
	a, draft, _ := entry0037(t, true)
	o := &originals21{approvalEnv: a}
	o.platform.ApprovalViews = nil
	o.platform.Materials = nil
	o.unavailable0037(t, draft)
	// 缺用途、缺密钥或只有无关用途时均不可借普通附件继续。
	store := data.SecretRepo{DB: a.db.Client, Keys: keys0034(t, "ASSET")}
	o.platform.Materials = func(int64) data.SecretRepo { return store }
	o.unavailable0037(t, draft)
	store.Uses.Clock = o
	o.unavailable0037(t, draft)
	store.Uses.Scopes = o.scopes
	store.Keys = nil
	o.unavailable0037(t, draft)
	store.Keys = keys0034(t, "PHONE")
	o.unavailable0037(t, draft)
}

// unavailable0037 初审前报错，保持没有号额、预留和待办的状态。
func (o *originals21) unavailable0037(t *testing.T, draft object) {
	t.Helper()
	o.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 503)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), o.db.Client
	if db.HcmTask.Query().ExistX(ctx) || db.HcmPerNumberHold.Query().ExistX(ctx) || db.HcmPerSeat.Query().ExistX(ctx) {
		t.Fatal("依赖缺失仍生成审批或预留")
	}
	if _, err := o.platform.PersonnelRecognitionRepo(identity22(t, o.reader), "MANUAL"); kerr.Code(err) != 503 {
		t.Fatal("缺识别资料服务未返回不可用")
	}
	if _, err := o.platform.PersonnelOriginals(identity22(t, o.checker)); kerr.Code(err) != 503 {
		t.Fatal("缺核看依赖未返回服务不可用")
	}
}
