// 在按 0009 正式保护切换过的随机模式中，用合成业务来源串联真实资料事务。
package localdb

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"go-wind-admin/app/admin/service/internal/roles"
	"image"
	"image/png"
	"sync"
	"testing"
	"time"

	// 使用真实的资料仓储和 Ent，授权及业务单据为合成数据。
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0020Guarded 必须真正安装原件引用及归属约束，兼容目录里的宽松结果不能代替。
func TestPER0020Guarded(t *testing.T) {
	f := guardedMaterial(t)
	plan, body := materialPlan(t)
	f.rejectReferences(t, plan)
	asset := f.attach(t, plan, body)
	f.readAndCheck(t, asset, body)
	f.recognize(t, asset, body)
	f.purge(t, asset)
}

// materialFixture 声明上游提供的模拟期限和授权，不代替真实单据与办理职责。
type materialFixture struct {
	ctx      context.Context    // 隔离的测试身份
	db       *Database          // 实际 0011 目录
	store    data.SecretRepo    // 0019 受控仓储
	decision data.PurgeDecision // 0055 的测试结论
}

// guardedMaterial 通过既有安装和签发夹具模拟受控启用，不改表、不改迁移。
func guardedMaterial(t *testing.T) *materialFixture {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	d := perInstallFixture(t)
	p := rehearsePER(t, d)
	signPERPermit(t, p)
	if d.Prepare(t.Context()) != nil {
		t.Fatal("兼容目录安装失败")
	}
	// 登记目标由迁移包给出，随受控增量同步，不在夹具写死。
	p.Before = perRead(t, d)
	p.Restored = p.Before
	p.Created = p.Before.Fingerprint
	p.Installed = migrations.PERGuardFingerprint()
	p.Fence.Version = "0011"
	signPERPermit(t, p)
	if d.Prepare(t.Context()) != nil || perRead(t, d).Stage != "0011" {
		t.Fatal("未启用 0009 保护")
	}
	return materialSources(t, d)
}

// materialSources 最小原单、命令及身份均在本次随机模式内，不启动审批或真实办理。
func materialSources(t *testing.T, d *Database) *materialFixture {
	t.Helper()
	if _, err := d.db.ExecContext(t.Context(), materialBase); err != nil {
		t.Fatal("合成来源不符合正式保护", err)
	}
	f := &materialFixture{db: d, ctx: viewer.NewSystemViewerContext(t.Context()), decision: data.PurgeKeep}
	// 分块接收和清扫共用本次隔离存储的互斥。
	var lock sync.Mutex
	jobs := data.MaterialJobs{WithParts: func(c context.Context, _ int64, run func(context.Context) error) error {
		lock.Lock()
		defer lock.Unlock()
		return run(c)
	}}
	f.store = data.SecretRepo{Jobs: jobs, Session: roles.Actor{TenantID: 1, BookID: 1, UserID: 31, MembershipID: 31}, DB: d.Client, Keys: materialKeys(t), Uses: data.UseGuard{Clock: f, Scopes: materialScopes},
		Authorize: func(context.Context, *ent.Tx, data.SecretRead) (string, error) {
			return materialDigest([]byte("access")), nil
		}}
	return f
}

// materialBase 单条语句内建立相互引用的原单及修订；命令只是受控外键样本。
const materialBase = `INSERT INTO hcm_tenant_guard(tenant_id) VALUES(1);
 INSERT INTO hcm_book(id,tenant_id,code,name,time_zone) VALUES(1,1,'A','合成','UTC');
 INSERT INTO sys_users(id,tenant_id,username) VALUES(31,1,'synthetic');
 INSERT INTO sys_memberships(id,tenant_id,user_id) VALUES(31,1,31);
 INSERT INTO hcm_account_epoch(user_id) VALUES(31);
 INSERT INTO hcm_person_binding(id,user_id,person_key,evidence_ref,bound_at)
 VALUES(31,31,'synthetic','test','2026-01-01T00:00:00Z');
 WITH original AS (INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key)
 VALUES(4,1,1,'PER','case-a','company') RETURNING id)
 INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload)
 SELECT 6,1,1,id,1,31,31,'entry','v1','{}' FROM original;
 INSERT INTO hcm_command(id,tenant_id,book_id,actor_key,action_code,object_key,request_key,request_digest,trace_id,outcome,result_ref)
 VALUES(5,1,1,'synthetic','PER_ENTRY','case-a','request-a',repeat('b',64),'trace-a','COMPLETED','test')`

// materialKeys 密钥仅在测试内存中临时生成，使用 0008 的检查方法。
func materialKeys(t *testing.T) *data.SecretKeys {
	var match [32]byte
	rand.Read(match[:])
	var keys []data.SecretKey
	for _, item := range []string{"TEMP", "ASSET", "READING", "REASON"} {
		k := envelope.EnvelopeKeys{Tenant: 1, Version: 1, MatchKey: match}
		rand.Read(k.SealKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		keys = append(keys, data.SecretKey{Item: item, Keys: k})
	}
	// 核验后清理用于登记的临时副本。
	defer clear(keys)
	ring, err := data.NewSecretKeys(keys)
	if err != nil {
		t.Fatal("未建立测试密钥簿")
	}
	return ring
}

// materialDigest 合成的授权范围或文件内容摘要。
func materialDigest(raw []byte) string {
	s := sha256.Sum256(raw)
	return hex.EncodeToString(s[:])
}

// materialPlan 只合成普通像素，不给引擎提交任何证卡内容。
func materialPlan(t *testing.T) (data.UploadPlan, []byte) {
	var b bytes.Buffer
	if png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 5, 5))) != nil {
		t.Fatal("合成文件失败")
	}
	p := data.UploadPlan{Tenant: 1, Book: 1, Member: 31, Binding: 31, Actor: "synthetic", Command: 5, Target: "case-a", Category: "ID_FRONT",
		Sequence: 1, Edition: 1, Extension: "png", Size: int64(b.Len()), Digest: materialDigest(b.Bytes())}
	return p, b.Bytes()
}

// materialScopes 同一事务下模拟已核实的单人照片。
func materialScopes(_ context.Context, _ *ent.Tx, links []data.SecretLink) (map[data.SecretLink]per.PurgeScope, error) {
	out := map[data.SecretLink]per.PurgeScope{}
	for _, k := range links {
		out[k] = per.PurgeScope{Certificate: true}
	}
	return out, nil
}

// Classify 只对锁内传入的实际用途版本出具测试结论。
func (f *materialFixture) Classify(_ context.Context, _ *ent.Tx, uses []data.PurgeUse) (map[data.PurgeUse]data.PurgeDecision, error) {
	out := map[data.PurgeUse]data.PurgeDecision{}
	for _, k := range uses {
		out[k] = f.decision
	}
	return out, nil
}

// upload 模拟上游已核准，保护仍由实际数据库判断。
func (f *materialFixture) upload() data.UploadRepo {
	return data.UploadRepo{Store: f.store, Guard: func(context.Context, *ent.Tx, data.UploadPlan) error { return nil }}
}

// rejectReferences 不存在的原命令或错误成员不能形成上传记录。
func (f *materialFixture) rejectReferences(t *testing.T, p data.UploadPlan) {
	bad := p
	bad.Command++
	if _, err := f.upload().Begin(f.ctx, bad); err == nil {
		t.Fatal("缺命令也能登记")
	}
	p.Member++
	if _, err := f.upload().Begin(f.ctx, p); err == nil || f.db.Client.HcmPerUpload.Query().CountX(f.ctx) != 0 {
		t.Fatal("错误成员或半份上传未拦截")
	}
}

// use 同一原单和本企业的受控用途。
func (f *materialFixture) use() data.SecretUse {
	due := time.Now().UTC().Add(time.Hour)
	return data.SecretUse{Tenant: 1, Book: 1, Case: 4, Command: 5, Company: "company", Subject: "synthetic", Scope: "case-a", Due: &due}
}

// attach 挂接失败不能遗留已受理的原件、密文及用途，正确重试仍走完整约束。
func (f *materialFixture) attach(t *testing.T, p data.UploadPlan, body []byte) data.UploadedAsset {
	r := f.upload()
	if _, err := r.Begin(f.ctx, p); err != nil {
		t.Fatal("登记失败", err)
	}
	block := data.UploadPart{Plan: p, Ordinal: 1, Size: p.Size, Digest: p.Digest, Content: bytes.NewReader(body)}
	if _, err := r.Receive(f.ctx, block); err != nil {
		t.Fatal("分块失败", err)
	}
	// 让挂接主动失败，确认真实仓储整体回滚。
	a := data.Adoption{Use: f.use(), Bind: func(context.Context, *ent.Tx, data.UploadedAsset) error { return errors.New("synthetic") }}
	if _, err := r.Attach(f.ctx, p, a); err == nil || f.db.Client.HcmPerSecret.Query().CountX(f.ctx) != 0 {
		t.Fatal("失败挂接未回滚")
	}
	return f.adopt(t, p, a)
}

// adopt 仍能在同一事务中看见已登记的原件，并随真实挂接一起提交。
func (f *materialFixture) adopt(t *testing.T, p data.UploadPlan, a data.Adoption) data.UploadedAsset {
	a.Bind = func(ctx context.Context, tx *ent.Tx, asset data.UploadedAsset) error {
		_, err := tx.HcmPerAsset.Get(ctx, asset.ID)
		return err
	}
	asset, err := f.upload().Attach(f.ctx, p, a)
	if err != nil {
		t.Fatal("正式挂接失败", err)
	}
	return asset
}
