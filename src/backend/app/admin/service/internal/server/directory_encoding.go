// 用户目录里没有给出的联系方式整项不输出，不用空值或星号占位。
package server

import (
	"encoding/json"

	identity "go-wind-admin/api/gen/go/identity/service/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

// directoryJSON 只处理用户行的手机和邮箱。组织、岗位和角色沿用原有编码，零值照常输出。
func directoryJSON(out *identity.DirectoryList) (any, error) {
	// 只有用户行带登录名，同一份列表里的类型一致。
	if len(out.Items) == 0 || out.Items[0].Username == "" {
		return out, nil
	}
	raw, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(out)
	if err != nil {
		return nil, err
	}
	// 总数等其他项原样保留。
	var page map[string]json.RawMessage
	if err = json.Unmarshal(raw, &page); err != nil {
		return nil, err
	}
	if page["items"], err = userRowsJSON(page["items"], out.Items); err != nil {
		return nil, err
	}
	body, err := json.Marshal(page)
	return json.RawMessage(body), err
}

// userRowsJSON 逐行去掉没有给出的联系方式，行的先后不变。
func userRowsJSON(raw json.RawMessage, items []*identity.DirectoryItem) (json.RawMessage, error) {
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	for n, row := range rows {
		omitContact(row, items[n])
	}
	return json.Marshal(rows)
}

// omitContact 没有内容的手机和邮箱不留键。
func omitContact(row map[string]json.RawMessage, item *identity.DirectoryItem) {
	if item.Phone == "" {
		delete(row, "phone")
	}
	if item.Email == "" {
		delete(row, "email")
	}
}
