// 核对目录两类统计的 JSON 传输边界。
package server_test

import (
	"strings"
	"testing"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

// TestDirectoryCountJSON 数值超过 JS 的安全整数仍应按十进制字符串往返。
func TestDirectoryCountJSON(t *testing.T) {
	before := &api.DirectoryList{Total: 9007199254740993, RootCount: 9007199254740992}
	payload, err := protojson.Marshal(before)
	if err != nil || !strings.Contains(string(payload), `"total":"9007199254740993"`) || !strings.Contains(string(payload), `"rootCount":"9007199254740992"`) {
		t.Fatal("目录统计精度丢失")
	}
	after := new(api.DirectoryList)
	if err = protojson.Unmarshal(payload, after); err != nil || after.Total != before.Total || after.RootCount != before.RootCount {
		t.Fatal("解码未保留两类统计")
	}
}
