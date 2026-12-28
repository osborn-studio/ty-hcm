// 从本人专用入口逐块归单，证件和银行卡分开计期，授权变更不能沿用旧票据。
package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/pkg/entgo/viewer"
)

// intake0035 持有登录人、原单和合成用途守卫，核看走正式服务。
type intake0035 struct {
	*originals21                  // 审批账号和实际仓储
	self         data.EntryReader // 本人专用入口
	draft        object           // 公共送审的页面版本
	ctx          context.Context  // 合成测试上下文
}

// start0035 在已发单的当前原单上启用合成本人与受控材料。
func start0035(t *testing.T) *intake0035 {
	t.Helper()
	a, draft := intakeEnv0037(t)
	return a.openIntake0035(t, draft)
}

// openIntake0035 本人领取该次发单所建的独立资料范围。
func (a *approvalEnv) openIntake0035(t *testing.T, draft object) *intake0035 {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	o := &originals21{approvalEnv: a, d: db.HcmPerDocket.Query().OnlyX(ctx)}
	self := self0035(t, a, o.d)
	writer := fmt.Sprintf("registration:%d:user:%d", self.Access.RegistrationID, self.Access.UserID)
	fields := []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.holder", "bank.number", "bank.photo"}
	raw, err := json.Marshal(fields)
	ensure(t, err)
	// 重新置回本例本人填写步骤，去掉审批夹具预置的虚拟照片引用。
	o.d = db.HcmPerDocket.UpdateOne(o.d).SetWriterRef(writer).SetFillMode("SELF").SetStage("FILL").SetEffectiveOn(time.Now().UTC()).SetAllowedFields(raw).AddVersion(1).SaveX(ctx)
	self.Page.Version = o.d.Version
	o.platform.ApprovalViews = nil
	o.keyRows = keyRows0034(t, "TEMP", "ASSET", "PHONE", "ID", "NAME", "CARD", "REASON", "READING")
	t.Cleanup(func() { clear(o.keyRows) })
	keys := formalKeysFromRows0037(t, o.keyRows)
	// 正式材料提供器装配后只补本次本人会话，不替换 Uses 或 Jobs。
	o.reader.http = server.NewPersonnelHTTP(o.platform, db, keys)
	o.checker.http = o.reader.http
	o.store = o.platform.Materials(1)
	o.store.Session = self.Actor
	return &intake0035{o, self, draft, ctx}
}

// photoJobs0035 隔离目录的删除互斥只覆盖本例，生产环境须由实际清理服务装配。
func photoJobs0035() data.MaterialJobs {
	var lock sync.Mutex
	return data.MaterialJobs{WithParts: func(ctx context.Context, _ int64, run func(context.Context) error) error {
		lock.Lock()
		defer lock.Unlock()
		return run(ctx)
	}}
}

// command 为当前填写人和原单登记单独的业务命令。
func (v *intake0035) command(t *testing.T, code string) *ent.HcmCommand {
	t.Helper()
	key := rand.Text()
	return v.db.Client.HcmCommand.Create().SetTenantID(v.d.TenantID).SetBookID(v.d.BookID).SetActorKey(v.d.SubjectKey).SetActionCode(code).
		SetObjectKey(fmt.Sprintf("case:%d", v.d.CaseID)).SetRequestKey(key).SetRequestDigest(strings.Repeat("d", 64)).
		SetTraceID(key).SetOutcome("COMPLETED").SetResultRef(fmt.Sprint(v.d.RevisionID)).SaveX(v.ctx)
}

// stream0035 临时件首次登记后进入分块，不将照片直接写入原件表。
func (v *intake0035) stream0035(t *testing.T, category string, edition int64) data.EntryUpload {
	t.Helper()
	body := draftImage(t)
	if category == "ID_BOTH" {
		v.body = body
	}
	command := v.command(t, "PER_ASSET")
	p := data.UploadPlan{Command: command.ID, Category: category, Sequence: 1, Edition: edition, Extension: "png", Size: int64(len(body)), Digest: fmt.Sprintf("%x", sha256.Sum256(body))}
	u, err := v.self.Photos(v.store, v.d, p)
	ensure(t, err)
	if _, err = u.Begin(v.ctx); err != nil {
		t.Fatal("未登记本人上传", err)
	}
	// 只有业务入口提供资料意图，块内容不接受第二份目标。
	send0035(t, v.ctx, u, body)
	return u
}

// send0035 按真实分块上限和每块各自的摘要传输，末块使用剩余长度。
func send0035(t *testing.T, ctx context.Context, u data.EntryUpload, body []byte) {
	t.Helper()
	for i := int32(1); len(body) > 0; i++ {
		b := body[:min(len(body), perstore.ChunkSize)]
		part := data.UploadPart{Ordinal: i, Size: int64(len(b)), Digest: fmt.Sprintf("%x", sha256.Sum256(b)), Content: bytes.NewReader(b)}
		_, err := u.Receive(ctx, part)
		ensure(t, err)
		body = body[len(b):]
	}
}

// attach0035 归单后仅用持久化的新版重新打开下一次填写。
func (v *intake0035) attach0035(t *testing.T, category string, edition int64) per.Original {
	t.Helper()
	u := v.stream0035(t, category, edition)
	f, err := u.Attach(v.ctx)
	ensure(t, err)
	v.d = v.db.Client.HcmPerDocket.GetX(v.ctx, v.d.ID)
	v.self.Page.Version = v.d.Version
	if f.Category != category || f.Edition != edition || f.ID <= 0 || f.Secret <= 0 || f.Scope == "" || f.UID == "" {
		t.Fatal("原件定位缺失")
	}
	return f
}

// TestPER0035SecureUpload 分块后填写资格变化，旧票不能归单。已归单两类照片不能当作已确认。
func TestPER0035SecureUpload(t *testing.T) {
	v := start0035(t)
	id := v.attach0035(t, "ID_BOTH", 1)
	card := v.attach0035(t, "BANK_CARD", 1)
	if id.Secret == card.Secret || id.Scope == card.Scope || id.ID == card.ID {
		t.Fatal("银行卡复用证件原件")
	}
	if _, err := data.DocketOriginals(v.d); err == nil {
		t.Fatal("照片尚未签署便可以送审")
	}
	// 新照片未归单时切换填写代，合件和密封都必须回滚。
	u := v.stream0035(t, "ID_BOTH", 2)
	db := v.db.Client
	db.HcmPerDocket.UpdateOne(v.d).AddFillEpoch(1).AddVersion(1).ExecX(v.ctx)
	if _, err := u.Attach(v.ctx); err == nil || db.HcmPerAsset.Query().CountX(v.ctx) != 2 {
		t.Fatal("旧填写代归单或留下孤立原件")
	}
}

// TestPER0035UploadScope 未配置用途、错绑定和不可填写项均在首块前拒绝。
func TestPER0035UploadScope(t *testing.T) {
	v := start0035(t)
	p := data.UploadPlan{Command: v.command(t, "PER_ASSET").ID, Category: "BANK_CARD", Sequence: 1, Edition: 1, Extension: "png", Size: 1, Digest: strings.Repeat("a", 64)}
	v.noUpload0035(t, p)
	// 分块之前复查数据库中的准入，不能只信初始授权。
	u, err := v.self.Photos(v.store, v.d, p)
	ensure(t, err)
	v.db.Client.HcmPerEntryAccess.UpdateOne(v.self.Access).SetState("READ_ONLY").AddVersion(1).ExecX(v.ctx)
	if _, err = u.Begin(v.ctx); err != roles.ErrForbidden || v.db.Client.HcmPerUpload.Query().ExistX(v.ctx) {
		t.Fatal("授权变化仍有上传登记", err)
	}
}

// noUpload0035 分别检查用途、删除互斥与上传分类。
func (v *intake0035) noUpload0035(t *testing.T, p data.UploadPlan) {
	t.Helper()
	missing := v.store
	missing.Uses = data.UseGuard{}
	if _, err := v.self.Photos(missing, v.d, p); err == nil {
		t.Fatal("缺用途仍接收")
	}
	missing = v.store
	missing.Jobs = data.MaterialJobs{}
	if _, err := v.self.Photos(missing, v.d, p); err == nil {
		t.Fatal("没有临时件互斥仍接收")
	}
	if _, err := v.self.Photos(v.store, v.d, data.UploadPlan{Category: "IMPORT"}); err == nil {
		t.Fatal("入口可上传非本人材料")
	}
}
