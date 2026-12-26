// 只使用临时随机密钥和合成材料验证隔离区的密封回读。
package per

import (
	"bytes"
	"crypto/rand"
	"testing"
)

// envelopeKeys8 模拟受控设施分别保存的两类密钥及其既有校验值。
func envelopeKeys8() EnvelopeKeys {
	var keys EnvelopeKeys
	keys.Tenant, keys.Version = 1, 3
	rand.Read(keys.SealKey[:])
	rand.Read(keys.MatchKey[:])
	keys.SealCheck, keys.MatchCheck = keys.Checks()
	return keys
}

// TestPER0008Envelope 同一原文重复密封不同，每个字段均绑定认证上下文。
func TestPER0008Envelope(t *testing.T) {
	keys := envelopeKeys8()
	vault, err := NewEnvelope(keys)
	if err != nil {
		t.Fatal("已核密钥未通过")
	}
	ref := SecretRef{Tenant: 1, UID: "migration-1", Item: "ID", Version: 3}
	plain := []byte("synthetic-migration-record")
	one, err := vault.Seal(ref, plain)
	two, again := vault.Seal(ref, plain)
	read, opened := vault.Open(ref, one)
	// 标准 GCM 的随机数和认证标签均随密文保存。
	if err != nil || again != nil || opened != nil || !bytes.Equal(read, plain) || len(one) != len(plain)+28 || bytes.Equal(one[:12], two[:12]) || bytes.Contains(one, plain) {
		t.Fatal("密封或回读内容不符")
	}
	rejectScope8(t, vault, ref, one)
	rejectKey8(t, keys, one)
}

// rejectScope8 不允许跨企业、不可变编号、用途或版本挪用。
func rejectScope8(t *testing.T, v *Envelope, ref SecretRef, data []byte) {
	t.Helper()
	refs := []SecretRef{ref, ref, ref, ref}
	refs[0].Tenant++
	refs[1].UID += "x"
	refs[2].Item = "CARD"
	refs[3].Version++
	// 各字段独立改变均不能返回原文。
	for _, other := range refs {
		if got, err := v.Open(other, data); err == nil || got != nil {
			t.Fatal("错误归属仍可读")
		}
	}
	data[len(data)-1] ^= 1
	if got, err := v.Open(ref, data); err == nil || got != nil {
		t.Fatal("损坏资料未拒读")
	}
	data[len(data)-1] ^= 1
}

// rejectKey8 校验值由库外保存，不能按新到的密钥自行替换。
func rejectKey8(t *testing.T, k EnvelopeKeys, data []byte) {
	t.Helper()
	bad := []EnvelopeKeys{k, k, k, k, k, k}
	bad[0].SealKey[0] ^= 1
	bad[1].MatchKey[0] ^= 1
	bad[2].Version++
	bad[3].Tenant++
	bad[4].SealKey = bad[4].MatchKey
	bad[5].SealKey = [32]byte{}
	// 即使校验值自洽，也不能接受复用或全零的密钥。
	for i := 4; i < 6; i++ {
		bad[i].SealCheck, bad[i].MatchCheck = bad[i].Checks()
	}
	checkRejectedKeys8(t, bad)
	rejectOther8(t, data)
}

// checkRejectedKeys8 按既有校验值逐项检查。
func checkRejectedKeys8(t *testing.T, bad []EnvelopeKeys) {
	t.Helper()
	for _, keys := range bad {
		if v, err := NewEnvelope(keys); v != nil || err == nil {
			t.Fatal("无效密钥通过启动核验")
		}
	}
}

// rejectOther8 另一个校验完备的独立密钥也不能读出原件。
func rejectOther8(t *testing.T, data []byte) {
	t.Helper()
	other, err := NewEnvelope(envelopeKeys8())
	if err != nil {
		t.Fatal("第二份密钥登记失败")
	}
	if got, err := other.Open(SecretRef{Tenant: 1, UID: "migration-1", Item: "ID", Version: 3}, data); err == nil || got != nil {
		t.Fatal("其他独立密钥读出资料")
	}
}

// TestPER0008Marker 固定匹配键下更换加密版本不改证件标记，企业之间无法共用。
func TestPER0008Marker(t *testing.T) {
	keys := envelopeKeys8()
	value := []byte("synthetic-evidence")
	first := marker8(t, keys, value)
	keys.Version++
	rand.Read(keys.SealKey[:])
	keys.SealCheck, _ = keys.Checks()
	// 仅变更加密键，保留原匹配键及其校验值。
	if first != marker8(t, keys, value) || first == marker8(t, keys, []byte("another")) {
		t.Fatal("匹配标记没有按独立用途保持")
	}
	keys.Tenant++
	keys.SealCheck, keys.MatchCheck = keys.Checks()
	if first == marker8(t, keys, value) {
		t.Fatal("企业之间错误复用标记")
	}
}

// marker8 空资料不参与匹配，非空资料只留下固定长度标记。
func marker8(t *testing.T, k EnvelopeKeys, data []byte) string {
	t.Helper()
	v, err := NewEnvelope(k)
	if err != nil {
		t.Fatal("登记值不符")
	}
	marker, err := v.Marker(data)
	_, empty := v.Marker(nil)
	if len(marker) != 64 || err != nil || empty == nil {
		t.Fatal("证件标记不符")
	}
	return marker
}
