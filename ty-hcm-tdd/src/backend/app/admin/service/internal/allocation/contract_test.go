// 接口只能引用受控目录中的标识，版本和确认边界不得退化。
package allocation

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"strings"
	"testing"
)

// TestAllocationContract 目标与请求标识绑定，确认不重新传入范围。
func TestAllocationContract(t *testing.T) {
	in := &api.AllocationInput{GuardVersion: 9007199254740993}
	b, err := protojson.Marshal(in)
	if err != nil || !strings.Contains(string(b), `"guardVersion":"9007199254740993"`) {
		t.Fatal("版本精度丢失")
	}
	fields := (&api.AllocationConfirm{}).ProtoReflect().Descriptor().Fields()
	if fields.Len() != 5 || fields.ByName("ticket") == nil || fields.ByName("request_key") == nil {
		t.Fatal("确认含额外字段")
	}
}
