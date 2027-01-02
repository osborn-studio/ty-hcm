// 对外返回逐项来自读取结果，字段集合与约定一致。
package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// TestPERSelf0003Project 每一项写到同名字段，不串位也不遗漏。
func TestPERSelf0003Project(t *testing.T) {
	job := directory.MyProfileJob{Company: "1", StaffNo: "2", Department: "3", Store: "4", Position: "5",
		Supervisor: "6", Relation: "7", Status: "8", HiredOn: "9"}
	got := projectMyProfile(directory.MyProfile{Linked: true, Name: "0", Jobs: []directory.MyProfileJob{job}})
	require.True(t, got.Linked)
	require.Equal(t, "0", got.Name)
	require.Len(t, got.Jobs, 1)
	want := &api.MyProfileJob{Company: "1", StaffNo: "2", Department: "3", Store: "4", Position: "5",
		Supervisor: "6", Relation: "7", Status: "8", HiredOn: "9"}
	require.Equal(t, want, got.Jobs[0])
}

// TestPERSelf0003Proto 协议字段与约定逐一相等，多一个字段就不通过。
func TestPERSelf0003Proto(t *testing.T) {
	// 按协议声明顺序取对外字段名。
	names := func(m protoreflect.MessageDescriptor) []string {
		var out []string
		for i := range m.Fields().Len() {
			out = append(out, m.Fields().Get(i).JSONName())
		}
		return out
	}
	require.Equal(t, []string{"linked", "name", "jobs"}, names((&api.MyProfileReply{}).ProtoReflect().Descriptor()))
	require.Equal(t, []string{"company", "staffNo", "department", "store", "position", "supervisor", "relation", "status", "hiredOn"},
		names((&api.MyProfileJob{}).ProtoReflect().Descriptor()))
}
