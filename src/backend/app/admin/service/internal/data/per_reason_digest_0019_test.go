// 旧字段说明使用单个密文元素的数组摘要，兼容范围不能扩展到其他用途。
package data

import (
	"encoding/json"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// TestPER0019ReasonDigest 两类说明均须验摘要，仅字段说明可读历史格式。
func TestPER0019ReasonDigest(t *testing.T) {
	keys := keys19("FIELD_REASON", "DECISION_REASON")
	defer clear(keys)
	k, err := NewSecretKeys(keys)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range keys {
		v := reasonCipher19(t, k, row.Item)
		// 复原整组指定原先调用 orgDigest(cipher) 的编码。
		wrapped, err := json.Marshal([]any{v.body})
		if err != nil {
			t.Fatal(err)
		}
		r := &ent.HcmPerSecret{TenantID: 1, UID: v.ref.UID, Item: row.Item, KeyVersion: v.ref.Version, Cipher: &v.body, Digest: sumText(wrapped)}
		verifyReason19(t, k, r, row.Item == "FIELD_REASON")
		r.Digest = sumText([]byte("错误摘要"))
		verifyReason19(t, k, r, false)
		r.Digest = sumText(v.body)
		verifyReason19(t, k, r, true)
	}
}

// reasonCipher19 各用途使用本用途的真密文，隔离摘要校验与认证失败。
func reasonCipher19(t *testing.T, k *SecretKeys, item string) sealedValue {
	t.Helper()
	v, err := k.seal(envelope.SecretRef{Tenant: 1, UID: "synthetic", Item: item}, []byte("合成资料"))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// verifyReason19 失败路径不可交付正文。
func verifyReason19(t *testing.T, k *SecretKeys, r *ent.HcmPerSecret, ok bool) {
	t.Helper()
	b, err := k.verify(r)
	defer clear(b)
	if (err == nil) != ok || ok && string(b) != "合成资料" || !ok && b != nil {
		t.Error("说明的摘要兼容范围或验读结果有误", r.Item)
	}
}
