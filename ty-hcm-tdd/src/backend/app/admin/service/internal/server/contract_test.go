// 从客户端可观察的 JSON 约定验证协议兼容和整数精度。
package server

import (
	hcmv1 "go-wind-admin/api/gen/go/hcm/service/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"strings"
	"testing"
)

// 平台旧版登录与新增业务接口的命名规则不同。
func TestWireContract(t *testing.T) {
	data, err := protojson.Marshal(&hcmv1.TokenReply{AccessToken: "sample", ExpiresIn: 120})
	if err != nil || !strings.Contains(string(data), `"access_token"`) || !strings.Contains(string(data), `"expires_in"`) {
		t.Fatal("平台登录字段不兼容", err)
	}
	data, err = protojson.Marshal(&hcmv1.RoleChange{ExpectedVersion: 9007199254740993})
	if err != nil || !strings.Contains(string(data), `"expectedVersion"`) || !strings.Contains(string(data), `"9007199254740993"`) {
		t.Fatal("业务版本号精度丢失", err)
	}
}
