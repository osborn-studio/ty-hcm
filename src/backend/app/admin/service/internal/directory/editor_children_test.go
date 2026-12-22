package directory

import (
	"testing"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	identity "go-wind-admin/api/gen/go/identity/service/v1"
)

// editorChildCase 分别验证每一种外层授权依据。
type editorChildCase struct {
	name    string              // 场景
	mutate  func(*api.UserEdit) // 改动
	wantErr bool                // 期望拒绝
}

// validEditor 每次重建合法原型，避免测试之间共享修改。
func validEditor() *api.UserEdit {
	return &api.UserEdit{
		Directory: &identity.DirectoryChange{
			Id: 18, ExpectedVersion: "87", Data: &identity.DirectoryItem{}, RequestKey: "change7",
		},
		AccountVersion: 1,
		GuardVersion:   4,
		Reason:         "分配岗位",
		Allocations:    []*api.AllocationInput{{RoleId: 9, Action: "ASSIGN"}},
	}
}

// runEditor 按业务顺序执行校验和嵌套字段补齐。
func runEditor(in *api.UserEdit) error {
	if err := validateEditor(in); err != nil {
		return err
	}
	return normalizeEditor(in)
}

// editorChildCases 覆盖伪造继承字段及同角色重复分配。
func editorChildCases() []editorChildCase {
	return []editorChildCase{
		{name: "补齐嵌套字段"},
		{name: "伪造用户编号", mutate: func(in *api.UserEdit) { in.Allocations[0].UserId = 7 }, wantErr: true},
		{name: "伪造请求键", mutate: func(in *api.UserEdit) { in.Allocations[0].RequestKey = "forged" }, wantErr: true},
		{name: "伪造原因", mutate: func(in *api.UserEdit) { in.Allocations[0].Reason = "伪造原因" }, wantErr: true},
		{name: "伪造企业版本", mutate: func(in *api.UserEdit) { in.Allocations[0].GuardVersion = 99 }, wantErr: true},
		{name: "同角色重复", mutate: func(in *api.UserEdit) {
			in.Allocations = append(in.Allocations, &api.AllocationInput{RoleId: 9, Action: "ASSIGN"})
		}, wantErr: true},
	}
}

// assertEditorChild 核验分配项继承了外层操作上下文。
func assertEditorChild(t *testing.T, got *api.AllocationInput) {
	t.Helper()
	if got.UserId != 18 {
		t.Errorf("UserId = %d，期望 18", got.UserId)
	}
	if got.RequestKey != "change7" {
		t.Errorf("RequestKey = %q，期望 change7", got.RequestKey)
	}
	if got.Reason != "分配岗位" {
		t.Errorf("Reason = %q，期望 分配岗位", got.Reason)
	}
	if got.GuardVersion != 4 {
		t.Errorf("GuardVersion = %d，期望 4", got.GuardVersion)
	}
}

// TestEditorChildFields 验证嵌套字段补齐、伪造拒绝和角色去重。
func TestEditorChildFields(t *testing.T) {
	for _, tt := range editorChildCases() {
		t.Run(tt.name, func(t *testing.T) {
			in := validEditor()
			if tt.mutate != nil {
				tt.mutate(in)
			}
			err := runEditor(in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("错误 = %v，期望报错 = %v", err, tt.wantErr)
			}
			if err == nil {
				assertEditorChild(t, in.Allocations[0])
			}
		})
	}
}
