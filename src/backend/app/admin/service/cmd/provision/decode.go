// 严格接收一份有界 JSON 申请。拒绝额外字段、拼接请求和大小写歧义。
package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/provision"
)

// decode 检查完整字节边界并使用显式字段契约反序列化。
func decode(r io.Reader) (provision.Input, error) {
	const limit = 64 << 10 // 单申请最多 64 KiB
	var in provision.Input
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || len(body) > limit || !utf8.Valid(body) || !uniqueKeys(body) {
		return in, provision.ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF {
		return provision.Input{}, provision.ErrInvalid
	}
	return in, nil
}

// uniqueKeys 本申请是扁平对象，标准库默认的重复键覆盖策略不适合核准数据。
func uniqueKeys(body []byte) bool {
	d := json.NewDecoder(bytes.NewReader(body))
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for d.More() {
		k, err := d.Token()
		key, ok := k.(string)
		key = strings.ToLower(key)
		if err != nil || !ok || seen[key] {
			return false
		}
		seen[key] = true
		if !nonNull(d) {
			return false
		}
	}
	return true
}

// nonNull 拒绝把显式空值解释为新建编号或缺省配置。
func nonNull(d *json.Decoder) bool {
	var value json.RawMessage
	return d.Decode(&value) == nil && !bytes.Equal(value, []byte("null"))
}
