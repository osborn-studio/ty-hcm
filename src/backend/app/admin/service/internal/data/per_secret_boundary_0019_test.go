// 核对密钥缺失、错误用途、轮换事务失败和白名单日志。
package data

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// TestPER0019MissingKey 未登记用途和已移除密钥均不可猜测或尝试其他版本。
func TestPER0019MissingKey(t *testing.T) {
	rows := keys19("CARD")
	ring, err := NewSecretKeys(rows)
	if err != nil {
		t.Fatal(err)
	}
	// 同一企业也不得跨资料用途猜测密钥。
	ref := envelope.SecretRef{Tenant: 1, UID: "test", Item: "ID", Version: 1}
	if _, err = ring.seal(ref, []byte("synthetic")); err == nil {
		t.Fatal("缺少用途仍加密")
	}
	if _, err = ring.open(sealedValue{ref, []byte("synthetic")}); err == nil {
		t.Fatal("缺少版本仍解密")
	}
	if _, err = ring.DocumentMarker("ID", []byte("example")); err == nil {
		t.Fatal("无证件用途仍匹配")
	}
	checkNumbers19(t)
}

// checkNumbers19 归属不明、空号码和错误编码均不能产生查重标记。
func checkNumbers19(t *testing.T) {
	known, err := NewSecretKeys(keys19("ID"))
	if err != nil {
		t.Fatal(err)
	}
	for _, number := range [][]byte{nil, {0xff}, bytes.Repeat([]byte("a"), 65)} {
		if _, err = known.DocumentMarker("ID", number); err == nil {
			t.Fatal("标记输入无效")
		}
	}
	if _, err = known.DocumentMarker("?", []byte("synthetic")); err == nil {
		t.Fatal("缺少证件类型")
	}
}

// TestPER0019KeyBoundary 拒绝跨企业和跨域复用，登记材料由所有者显式清除。
func TestPER0019KeyBoundary(t *testing.T) {
	keys := keys19("ID")
	cross := key19(keys[0].Keys.MatchKey, "CARD", 2)
	cross.Keys.Tenant++
	reused := key19(keys[0].Keys.MatchKey, "PHONE", 1)
	reused.Keys.SealKey = keys[0].Keys.MatchKey
	// 即使校验值随错误配置一起更新，也不能混用匹配键和加密键。
	for _, v := range []SecretKey{cross, reused, key19(keys[0].Keys.MatchKey, "ID", 1), key19(keys[0].Keys.MatchKey, "invalid", 2)} {
		v.Keys.SealCheck, v.Keys.MatchCheck = v.Keys.Checks()
		if _, err := NewSecretKeys(append(keys, v)); err == nil {
			t.Fatal("错误登记未拒绝")
		}
	}
}

// TestPER0019FaultLog 拒绝、超时和内部故障不能对外泄露细节，日志须可区分。
func TestPER0019FaultLog(t *testing.T) {
	ctx, old, _ := editions19(t)
	q := write19(t, ctx, old, []byte("synthetic-secret"))
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)
	// 验证授权失败、超时和库内摘要异常三种不同原因。
	checkRefusals19(t, old, ctx, q)
	old.DB.HcmPerSecret.UpdateOneID(q.Ref.ID).SetDigest(strings.Repeat("b", 64)).ExecX(ctx)
	denied19(t, ctx, old, q)
	for _, v := range []string{"REFUSED", "TIMEOUT", "FAILED"} {
		if !strings.Contains(buf.String(), v) || strings.Contains(buf.String(), "synthetic") {
			t.Fatal("安全日志分类或原文泄露", v)
		}
	}
}

// checkRefusals19 不透明权限错误不进入日志。
func checkRefusals19(t *testing.T, r SecretRepo, ctx context.Context, q SecretRead) {
	q.Ref.Tenant++
	denied19(t, ctx, r, q)
	q.Ref.Tenant--
	for _, cause := range []error{nil, errors.New("synthetic-denied"), context.DeadlineExceeded} {
		r.Authorize = func(context.Context, *ent.Tx, SecretRead) (string, error) { return "synthetic-bad-scope", cause }
		denied19(t, ctx, r, q)
	}
}

// TestPER0019Rollback 重封后模拟事务失败，旧密文必须保持可验。
func TestPER0019Rollback(t *testing.T) {
	ctx, old, r := editions19(t)
	q := write19(t, ctx, old, []byte("synthetic-rotate"))
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// 在同一数据库事务执行真实重封和验读后放弃提交。
	if _, err = r.Keys.rotate(ctx, tx, q.Ref, 1); err != nil || tx.Rollback() != nil {
		t.Fatal("回滚错误")
	}
	got, err := r.Read(ctx, q)
	if err != nil || string(got) != "synthetic-rotate" {
		t.Fatal("旧密文丢失")
	}
	next := rotate19(t, ctx, r, q.Ref)
	if _, err = r.Reseal(ctx, next, 1); err == nil {
		t.Fatal("行版本正确但原密钥版本错误仍接受")
	}
}
