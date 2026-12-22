// 核对账号协议的版本精度与二次确认边界。
package server

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"strings"
	"testing"
)

// TestAccountContract 预览提交分开，确认只携带原请求标识和不透明票据。
func TestAccountContract(t *testing.T) {
	data, err := protojson.Marshal(&api.AccountChange{ExpectedVersion: 9007199254740993})
	if err != nil || !strings.Contains(string(data), `"expectedVersion":"9007199254740993"`) {
		t.Fatal("账号版本精度丢失")
	}
	fields := (&api.AccountConfirm{}).ProtoReflect().Descriptor().Fields()
	if fields.Len() != 4 || fields.ByName("id") == nil || fields.ByName("action") == nil || fields.ByName("ticket") == nil || fields.ByName("request_key") == nil {
		t.Fatal("确认协议越出预览边界")
	}
}
