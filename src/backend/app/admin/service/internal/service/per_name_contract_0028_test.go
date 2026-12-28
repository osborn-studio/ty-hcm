// 同名任务原件清单仅暴露客户端看件所需定位，不能输出密文或后台用途编号。
package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// TestPER0028NameTaskOriginalContract 清单随任务返回且不含密文定位和下载凭据。
func TestPER0028NameTaskOriginalContract(t *testing.T) {
	fields := (&api.NameTask{}).ProtoReflect().Descriptor().Fields()
	field := fields.ByName("originals")
	require.NotNil(t, field)
	require.Equal(t, protoreflect.Repeated, field.Cardinality())
	// 客户端只需照片号、照片版、分类和属于比对哪一侧。
	items := field.Message().Fields()
	for _, name := range []protoreflect.Name{"asset_id", "edition", "category", "candidate"} {
		require.NotNil(t, items.ByName(name))
	}
	require.Equal(t, 4, items.Len())
}
