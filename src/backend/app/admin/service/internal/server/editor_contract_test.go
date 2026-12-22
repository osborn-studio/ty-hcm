// 用户编辑契约属于同一套 Holo 目录，不重建用户标识。
package server_test

import (
	api "go-wind-admin/api/gen/go/identity/service/v1"
	"google.golang.org/protobuf/reflect/protoreflect"
	"testing"
)

// TestEditorContract 保留原岗位集合编码，主岗稳定编号作为独立字段。
func TestEditorContract(t *testing.T) {
	fields := (&api.DirectoryItem{}).ProtoReflect().Descriptor().Fields()
	jobs := fields.ByName("position_ids")
	if jobs == nil || jobs.Number() != 26 || !jobs.IsList() {
		t.Fatal("原兼岗契约变动")
	}
	primary := fields.ByName("primary_position_id")
	if primary == nil || primary.Number() != 31 || primary.Kind() != protoreflect.Uint32Kind || primary.IsList() {
		t.Fatal("主岗标识未定义")
	}
}
