//go:build perload

// 仅为隔离容量夹具生成合成密文，不接受外部内容或输出密钥。
package data

import (
	"crypto/rand"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// PageSampleValues 给每张合成入职单独立密封安排和未建档姓名，供集合写入。
func (k *SecretKeys) PageSampleValues() ([]byte, error) {
	var values []map[string]any
	for i := 1; i <= 998; i++ {
		fields := map[string]string{"OFFER": `{"Arrangement":{"Position":"post1","Relation":"FULL"}}`}
		if i <= 250 {
			fields["NAME"] = fmt.Sprintf("合成候选%d", i)
		}
		// 与正式资料使用同一密封和密文摘要算法。
		for item, value := range fields {
			v, err := k.seal(envelope.SecretRef{Tenant: 1, UID: rand.Text(), Item: item}, []byte(value))
			if err != nil {
				return nil, err
			}
			values = append(values, map[string]any{"n": i, "item": item, "uid": v.ref.UID, "cipher": v.body, "version": v.ref.Version, "digest": sumText(v.body)})
		}
	}
	return json.Marshal(values)
}
