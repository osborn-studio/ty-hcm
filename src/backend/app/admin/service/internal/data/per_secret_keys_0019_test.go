// 合成登记值验证按企业、用途、版本选择密封工具。
package data

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"testing"

	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// key19 所有材料临时随机产生，绝不读取真实密钥。
func key19(match [32]byte, item string, version int32) SecretKey {
	k := envelope.EnvelopeKeys{Tenant: 1, Version: version, MatchKey: match}
	rand.Read(k.SealKey[:])
	k.SealCheck, k.MatchCheck = k.Checks()
	return SecretKey{Item: item, Keys: k}
}

// keys19 构造本次独立企业的一组用途。
func keys19(items ...string) []SecretKey {
	var match [32]byte
	rand.Read(match[:])
	var rows []SecretKey
	// 同一企业的匹配键固定，加密密钥按用途分离。
	for _, item := range items {
		rows = append(rows, key19(match, item, 1))
	}
	return rows
}

// TestPER0019Keys 同一资料多次密封，切换后双读只写新版本。
func TestPER0019Keys(t *testing.T) {
	rows := keys19("ID", "CARD")
	ring, err := NewSecretKeys(rows)
	if err != nil {
		t.Fatal(err)
	}
	ref := envelope.SecretRef{Tenant: 1, Item: "ID", UID: rand.Text()}
	plain := []byte("synthetic-identity")
	a, err := ring.seal(ref, plain)
	b, again := ring.seal(ref, plain)
	// 不能在密文里看到样本，也不能重用随机数。
	if err != nil || again != nil || bytes.Equal(a.body, b.body) || bytes.Contains(a.body, plain) {
		t.Fatal("密封异常")
	}
	verifyRotation19(t, rows, a, plain)
	rejectWrongIdentity19(t, ring, a)
}

// verifyRotation19 新版写入与原匹配标记互相独立。
func verifyRotation19(t *testing.T, rows []SecretKey, a sealedValue, plain []byte) {
	marker := marker19(t, rows, plain)
	next, err := NewSecretKeys(append(rows, key19(rows[0].Keys.MatchKey, "ID", 2)))
	if err != nil {
		t.Fatal(err)
	}
	// 原版仍能读，按相同编号重封只写新版。
	got, read := next.open(a)
	b, write := next.seal(a.ref, plain)
	after, mark := next.DocumentMarker("ID", plain)
	other, diff := next.DocumentMarker("PASSPORT", plain)
	if read != nil || write != nil || mark != nil || diff != nil || !bytes.Equal(got, plain) || b.ref.Version != 2 || marker != after || other == after {
		t.Fatal("双读新写或分类型标记不符")
	}
}

// marker19 获得首版的合成匹配标记。
func marker19(t *testing.T, rows []SecretKey, plain []byte) string {
	old, err := NewSecretKeys(rows)
	if err != nil {
		t.Fatal(err)
	}
	// 用原版核准种类和完整号码。
	marker, err := old.DocumentMarker("ID", plain)
	if err != nil {
		t.Fatal(err)
	}
	return marker
}

// rejectWrongIdentity19 错企业、用途、编号和密钥版本各自拒读。
func rejectWrongIdentity19(t *testing.T, ring *SecretKeys, a sealedValue) {
	cases := []sealedValue{a, a, a, a}
	cases[0].ref.Tenant++
	cases[1].ref.Item = "CARD"
	cases[2].ref.UID = rand.Text()
	cases[3].ref.Version++
	// 任一错配不能带回正文。
	for _, v := range cases {
		if got, err := ring.open(v); err == nil || got != nil {
			t.Fatal("错配仍可读")
		}
	}
}

// TestPER0019Registration 启动时拒绝替换匹配键、混用用途和缺钥。
func TestPER0019Registration(t *testing.T) {
	rows := keys19("ID", "CARD")
	reused := rows[0]
	reused.Item = "PHOTO"
	bad := rows[1]
	bad.Keys.SealKey = [32]byte{}
	other := keys19("PHONE")[0]
	// 没有完整可信登记时不提供部分成功的实例。
	for _, extra := range []SecretKey{reused, bad, other, rows[0]} {
		if vault, err := NewSecretKeys(append(rows, extra)); vault != nil || err == nil {
			t.Fatal("核验未拒绝")
		}
	}
	if v, err := NewSecretKeys(nil); v != nil || err == nil {
		t.Fatal("未登记仍可用")
	}
}

// TestPER0019Snapshot 库外登记和原文均不允许随误传的快照序列化。
func TestPER0019Snapshot(t *testing.T) {
	rows := keys19("ID")
	raw, err := json.Marshal(rows)
	// 配置误入序列化边界也不能泄漏材料。
	if err != nil || bytes.Contains(raw, []byte("SealKey")) || bytes.Contains(raw, []byte("MatchKey")) {
		t.Fatal("快照可能泄露密钥")
	}
}
