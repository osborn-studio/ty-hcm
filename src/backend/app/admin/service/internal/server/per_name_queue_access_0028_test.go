// 待办列表与详情必须重新核当事人的现时来源和展示范围。
package server_test

import (
	"context"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"sync/atomic"
	"testing"
)

// TestPER0026FormalNameQueueLost 仍可登录选账的核对人失权后，旧池不再展示任何候选。
func TestPER0026FormalNameQueueLost(t *testing.T) {
	x := startProfileNameFormal26(t)
	submitMatchingName26(t, x)
	openSingleNameTask28(t, x)
	revokeCheckName28(t, x)
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Empty(t, page.Items)
}

// TestPER0026FormalNameQueueBatch 多稿待办与单稿的 SQL 查询数量一致，各自只返回本候选。
func TestPER0026FormalNameQueueBatch(t *testing.T) {
	x := startProfileNameFormal26(t)
	first := x.employ0037(t, formalApplicant0037{Name: "更正批量甲"})
	second := x.employ0037(t, formalApplicant0037{Name: "更正批量乙"})
	candidate := x.employ0037(t, formalApplicant0037{Name: "更正批量目标"})
	for _, id := range []int64{first.PersonID, second.PersonID} {
		in := x.identityInputFor26(t, id, "NAME", object{"value": "更正批量目标"})
		x.reader.call(t, profilePath26+"identity", in, 200)
	}
	// 用同一登录、同一批数据比对单条过滤与完整列表。
	checkListQueries28(t, x, candidate.PersonID)
}

// checkListQueries28 仅计正式请求的 Ent 查询，不修改结果。
func checkListQueries28(t *testing.T, x *formal0037, candidate int64) {
	t.Helper()
	var calls atomic.Int64
	x.db.Client.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(c context.Context, q ent.Query) (ent.Value, error) {
			calls.Add(1)
			return next.Query(c, q)
		})
	}))
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 2)
	full := calls.Swap(0)
	// 指定单行时仍需经过同一批资格校验。
	one := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{"reviewId": fmt.Sprint(page.Items[0].ReviewId)}, 200))
	require.Len(t, one.Items, 1)
	require.Equal(t, candidate, one.Items[0].CandidateId)
	require.Positive(t, calls.Load())
	require.Equal(t, calls.Load(), full)
}

// TestPER0028NameQueueLost 入职任务列表不能沿用撤权前的单一来源。
func TestPER0028NameQueueLost(t *testing.T) {
	x, _ := startNameEnv28(t, nameCatalog28)
	x.employ0037(t, formalApplicant0037{Name: "待办实时核查"})
	x.prepareApplicant0037(t, formalApplicant0037{Name: "待办实时核查"})
	d := x.register0037(t)
	x.fill0037(t, d)
	openSingleNameTask28(t, x)
	revokeCheckName28(t, x)
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Empty(t, page.Items)
}

// TestPER0026FormalQueuePair 同组两人各自由独立任务展示，详情也不能附带另一人。
func TestPER0026FormalQueuePair(t *testing.T) {
	x := startProfileNameFormal26(t)
	third := x.employ0037(t, formalApplicant0037{Name: "更正第三人"})
	_, candidate, out := submitMatchingName26(t, x)
	checkNameTask26(t, x, candidate, out)
	approvalConfirm(t, x.checker, approvalAction(out, "APPROVE"))
	in := x.identityInputFor26(t, third.PersonID, "NAME", object{"value": "更正核对同名"})
	next := x.reader.call(t, profilePath26+"identity", in, 200)
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 2)
	require.NotEqual(t, page.Items[0].CandidateId, page.Items[1].CandidateId)
	// 列表、详情和决定入口均使用本人任务独立定位。
	for _, item := range page.Items {
		require.Equal(t, parseRevision26(t, next), item.RevisionId)
		require.Len(t, item.Candidates, 1)
		require.Equal(t, item.CandidateId, item.Candidates[0].CandidateId)
		task := nameTask28(t, x.checker, item.ReviewId)
		require.Len(t, task.Candidates, 1)
		require.Equal(t, item.CandidateId, task.Candidates[0].CandidateId)
		require.NotEmpty(t, task.Originals)
		decideName28(t, x.checker, task)
	}
}
