// 受控来源只在原账套、授权对象和完整核准意图一致时采用。
package server_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// grantDocument 在受控服务端发布核准件，不把工作或证明塞进前端请求。
func grantDocument(t *testing.T, rows ...object) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sources.json")
	raw, err := json.Marshal(rows)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, 0600))
	t.Setenv("PLAT_GRANT_BASIS_FILE", path)
}

// directApproval 只核实给定的原直授请求。登记对象由有效绑定取得。
func directApproval(t *testing.T, f *fixture, q object) object {
	t.Helper()
	in := &api.DirectChange{}
	raw, err := json.Marshal(q)
	require.NoError(t, err)
	require.NoError(t, protojson.Unmarshal(raw, in))
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 同一账号后续绑定新当事人时，原直授仍按最初绑定核准。
	b := f.db.Client.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(in.UserId)), hcmpersonbinding.EndedAtIsNil()).
		Order(ent.Asc(hcmpersonbinding.FieldID)).FirstX(ctx)
	return grantApproval(t, f, b.PersonKey, in)
}

// grantApproval 与平台核准人共用确定的原请求内容，换版、预约、目标不容互换。
func grantApproval(t *testing.T, f *fixture, key string, in proto.Message) object {
	t.Helper()
	book := f.db.Client.HcmBook.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	buf, err := proto.MarshalOptions{Deterministic: true}.Marshal(in)
	require.NoError(t, err)
	return object{"tenant": book.TenantID, "book": book.ID, "person": key, "kind": "DIRECT_GRANT",
		"intent": fmt.Sprintf("%x", sha256.Sum256(buf)), "proof": "approval-37", "independent": true}
}

// TestPERGrantIndependent 不能按账号认领，核准独立管理可从没有任何工作的人员开始。
func TestPERGrantIndependent(t *testing.T) {
	f := templateFixture(t)
	id, _ := bindEditor(t, f)
	q := directRequest(t, f, id, "GRANT")
	grantDocument(t, directApproval(t, f, q))
	directCommit(t, f, q)
	ctx := viewer.NewSystemViewerContext(t.Context())
	b := f.db.Client.HcmPerGrantBasis.Query().Where(hcmpergrantbasis.SourceKey("DIRECT_GRANT")).OnlyX(ctx)
	require.Equal(t, "INDEPENDENT", b.State)
	require.Equal(t, "approval-37", b.ProofRef)
	require.Nil(t, b.AccessLinkID)
	require.Zero(t, f.db.Client.HcmPerEmployment.Query().CountX(ctx))
}

// TestPERGrantBadProof 申明的工作不存在时整笔停止，不得部分提交或替换为独立管理。
func TestPERGrantBadProof(t *testing.T) {
	f := templateFixture(t)
	id, _ := bindEditor(t, f)
	q := directRequest(t, f, id, "GRANT")
	a := directApproval(t, f, q)
	a["independent"], a["jobs"] = false, []int64{999}
	grantDocument(t, a)
	f.call(t, accessRoot+"preview", q, 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	n := f.db.Client.HcmCommand.Query().CountX(ctx)
	f.call(t, accessRoot+"apply", q, 409)
	require.Zero(t, f.db.Client.HcmDirectGrant.Query().CountX(ctx))
	require.Equal(t, n, f.db.Client.HcmCommand.Query().CountX(ctx))
	require.Zero(t, f.db.Client.HcmPerAccessLink.Query().CountX(ctx))
}

// TestPERGrantNewAccount 首次对人同时分工时，审批按核准人员和实际请求匹配，不看账号编号。
func TestPERGrantNewAccount(t *testing.T) {
	f := templateFixture(t)
	catalog(t, f, "two")
	role := enterpriseMemberRole(t, f)
	in, _ := soleLinkInput(t, f)
	item := editorAllocation(role, "a")
	in["allocations"] = []object{item}
	raw, err := json.Marshal(item)
	require.NoError(t, err)
	q := &api.AllocationInput{}
	require.NoError(t, protojson.Unmarshal(raw, q))
	// 内层请求键和理由继承原编辑单，审批时尚无自增账号号。
	q.RequestKey = in["directory"].(object)["requestKey"].(string)
	q.Reason = in["reason"].(string)
	_, err = fmt.Sscan(fmt.Sprint(in["guardVersion"]), &q.GuardVersion)
	require.NoError(t, err)
	a := grantApproval(t, f, "m1", q)
	a["kind"] = "ASSIGNMENT"
	grantDocument(t, a)
	checkNewSource(t, f, in)
}

// checkNewSource 只有实际确认的那次分配对应一份独立批准。
func checkNewSource(t *testing.T, f *fixture, in object) {
	t.Helper()
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
	b := f.db.Client.HcmPerGrantBasis.Query().Where(hcmpergrantbasis.SourceKey("ASSIGNMENT")).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	require.Equal(t, "INDEPENDENT", b.State)
	require.Equal(t, "approval-37", b.ProofRef)
}
