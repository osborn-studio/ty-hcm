// 合并期间换的资料以主档登记，拆开后仍要能按期清除。恢复的原卡先后有两段用途，不能互相混用。
package data

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER84RetentionHolder 用途主体只认工作所属档案和它并入过的主档，原单也须是同一人。
func TestPER84RetentionHolder(t *testing.T) {
	people := map[int64]*ent.HcmPerPerson{1: {ID: 1, PersonKey: "a"}, 2: {ID: 2, PersonKey: "b"}, 3: {ID: 3, PersonKey: "c"}}
	f := &retentionBatch{retentionWork: retentionWork{people: people, roots: map[int64][]int64{1: {2}}}}
	job := &ent.HcmPerEmployment{ID: 7, PersonID: 1}
	require.True(t, f.owns(job, nil, "a"))
	require.True(t, f.owns(job, nil, "b"))
	require.False(t, f.owns(job, nil, "c"))
	require.False(t, f.owns(job, nil, ""))
	// 没有合并过的工作不能借主档的用途。
	require.False(t, f.owns(&ent.HcmPerEmployment{ID: 8, PersonID: 2}, nil, "a"))
	// 原单上的工作和人必须与用途主体一致。
	work, owner, other := int64(7), int64(1), int64(2)
	require.True(t, f.owns(job, &ent.HcmPerDocket{EmploymentID: &work, PersonID: &owner}, "a"))
	require.True(t, f.owns(job, &ent.HcmPerDocket{EmploymentID: &work, PersonID: &other}, "b"))
	require.False(t, f.owns(job, &ent.HcmPerDocket{EmploymentID: &work, PersonID: &owner}, "b"))
	require.False(t, f.owns(job, &ent.HcmPerDocket{PersonID: &owner}, "a"))
}

// TestPER84LatestUses 同一工作首尾相接的两段用途只取后一段，重叠的全部保留，由唯一性核对拒绝。
func TestPER84LatestUses(t *testing.T) {
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	cut, resume := start.AddDate(0, 0, 10), start.AddDate(0, 0, 20)
	first := &ent.HcmPerRetention{ID: 1, BookID: 1, ScopeKey: "profile:7:CARD", FromAt: start, UseUntil: &cut}
	second := &ent.HcmPerRetention{ID: 2, BookID: 1, ScopeKey: "profile:7:CARD", FromAt: resume}
	other := &ent.HcmPerRetention{ID: 3, BookID: 1, ScopeKey: "profile:8:CARD", FromAt: start}
	require.ElementsMatch(t, []*ent.HcmPerRetention{second, other}, latestUses([]*ent.HcmPerRetention{first, second, other}))
	require.ElementsMatch(t, []*ent.HcmPerRetention{second, other}, latestUses([]*ent.HcmPerRetention{other, second, first}))
	// 未结束的前一段与后一段重叠，不能自行挑一段。
	open := &ent.HcmPerRetention{ID: 4, BookID: 1, ScopeKey: "profile:7:CARD", FromAt: start}
	require.Len(t, latestUses([]*ent.HcmPerRetention{open, second}), 2)
}
