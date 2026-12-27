// 重开使用原单及结束版唯一定位。旧照片、本人确认和已结工资不得跟随新单复活。
package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// reissueSample 已取消单只有本店有入职办理权的 HR 可以重开。
func reissueSample() ReissueScope {
	v, g, _ := absenceSample()
	v.Execution, v.Review.Stage = "TERMINATED", "CANCELLED"
	v.Review.Answer.Accepted = 2
	v.Review.Mode = "PROXY"
	s := ReissueScope{Source: v, Grant: g, NoEmployment: true, NumberReady: true}
	for i, key := range []string{"offer", "name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.number", "bank.photo", "materials"} {
		s.Copies = append(s.Copies, ReissueItem{Field: key, Ref: int64(i + 1), Version: 1, Readable: true, Reusable: true, Until: v.Now.Add(time.Hour)})
	}
	return s
}

// TestPER0043Reissue 原内容齐全才到待核验，缺件或未填回待填写。
func TestPER0043Reissue(t *testing.T) {
	s := reissueSample()
	p, err := s.Plan()
	require.NoError(t, err)
	require.Equal(t, "VERIFY", p.Stage)
	require.Equal(t, int64(1), p.Content.Offer)
	require.Zero(t, p.Content.Truth)
	require.Zero(t, p.Content.ProxyBy)
	require.Empty(t, p.Content.Returns)
	// 过期、无原权限及缺新单用途的引用不能复制。
	s.Copies[5].Until = s.Source.Now
	s.Copies[8].Readable = false
	s.Copies[9].Reusable = false
	p, err = s.Plan()
	require.NoError(t, err)
	require.Equal(t, "FILL", p.Stage)
	for _, key := range []string{"identity.photo", "bank.photo", "materials"} {
		require.NotContains(t, p.Content.Fields, key)
	}
}

// TestPER0043BeforeFilling 发起后未填已取消，尚无原执行和批准也能重开待填写。
func TestPER0043BeforeFilling(t *testing.T) {
	s := reissueSample()
	s.Source.Execution, s.Source.Approved = "NONE", false
	s.Source.Key.Execution, s.Source.Key.Generation = 0, 0
	s.Copies = s.Copies[:1]
	p, err := s.Plan()
	require.NoError(t, err)
	require.Equal(t, "FILL", p.Stage)
	require.Empty(t, p.Content.Fields)
}

// TestPER0043Shared 最后一份在职结束必须重拍，已有在职用当前只读版本。
func TestPER0043Shared(t *testing.T) {
	s := reissueSample()
	s.WasShared = true
	p, err := s.Plan()
	require.NoError(t, err)
	require.Equal(t, "FILL", p.Stage)
	require.NotContains(t, p.Content.Fields, "identity.photo")
	require.NotContains(t, p.Content.Fields, "bank.photo")
	// 仍在职时不得带回原来的卡号。
	s.Shared = true
	for _, item := range s.Copies[1:9] {
		item.Current = true
		item.Ref += 100
		s.Copies = append(s.Copies, item)
	}
	p, err = s.Plan()
	require.NoError(t, err)
	require.True(t, p.ReadOnly)
	require.Equal(t, int64(108), p.Content.Fields["bank.number"].Ref)
}

// TestPER0043ReopenGuard 已来过的必须按真实日期重报，只交未结事项。
func TestPER0043ReopenGuard(t *testing.T) {
	s := reissueSample()
	s.Source = closureSample().Case
	s.Source.Execution, s.Source.Review.Stage = "TERMINATED", "CANCELLED"
	s.Resolved = true
	s.Unsettled = []int64{9, 15}
	_, err := s.Plan()
	require.Error(t, err)
	s.ActualAllowed = true
	// 原安排已到期时不能沿用；重新核准安排后才能按实重报。
	_, err = s.Plan()
	require.Error(t, err)
	s.Copies[0].Until = s.Source.Now.Add(time.Hour)
	p, err := s.Plan()
	require.NoError(t, err)
	require.Equal(t, "2028-02-24", p.Day)
	require.Equal(t, "episode", p.Episode)
	require.Equal(t, []int64{9, 15}, p.Unsettled)
}

// TestPER0043Number 号尽或共用资料未解决不能直接建立关联。
func TestPER0043Number(t *testing.T) {
	s := reissueSample()
	s.NumberReady = false
	_, err := s.Plan()
	require.Error(t, err)
	s.NumberReady, s.Shared = true, true
	_, err = s.Plan()
	require.Error(t, err)
}

// reissueFake 模拟唯一约束，原单记录保留不改。
type reissueFake struct {
	mu    sync.Mutex   // 保护替身的唯一关联
	s     ReissueScope // 原单依据
	count int          // 真正建立的新单数
	lose  bool         // 首次提交后丢失返回
}

// LockReissue 返回当前已保存的唯一关联。
func (f *reissueFake) LockReissue(context.Context, *ent.Tx, ReissueKey) (ReissueScope, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.s, nil
}

// CreateOnce 同一原单结束版冲突时读取已建立的关联。
func (f *reissueFake) CreateOnce(_ context.Context, _ *ent.Tx, p ReissuePlan) (ReissueReceipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.s.Linked == nil {
		f.s.Linked = &ReissueReceipt{Key: p.Key, NewCase: 51}
		f.count++
	}
	if f.lose {
		f.lose = false
		return ReissueReceipt{}, errors.New("模拟失联")
	}
	return *f.s.Linked, nil
}

// TestPER0043ReissueOnce 连点及失联重试只读新单，重放时仍需当前权限。
func TestPER0043ReissueOnce(t *testing.T) {
	f := &reissueFake{s: reissueSample(), lose: true}
	s := ReissueService{Port: f}
	q := f.s.Key()
	first, err := s.Reopen(t.Context(), &ent.Tx{}, q)
	require.Error(t, err)
	require.Zero(t, first)
	// 即使原资料此时已经过期，也只回核准的新单标识。
	f.s.Copies = nil
	id, err := s.Reopen(t.Context(), &ent.Tx{}, q)
	require.NoError(t, err)
	require.Equal(t, int64(51), id)
	require.Equal(t, 1, f.count)
	f.s.Grant.Actor.Handle = false
	_, err = s.Reopen(t.Context(), &ent.Tx{}, q)
	require.Error(t, err)
}

// TestPER0043ReissueConcurrent 同时点击的两个命令仅受理一张新单。
func TestPER0043ReissueConcurrent(t *testing.T) {
	f := &reissueFake{s: reissueSample()}
	s := ReissueService{Port: f}
	key, result := f.s.Key(), make(chan int64, 2)
	for range 2 {
		go func() {
			id, err := s.Reopen(t.Context(), &ent.Tx{}, key)
			if err != nil {
				result <- 0
				return
			}
			result <- id
		}()
	}
	// 两个调用完成后再查替身的唯一记录。
	require.Equal(t, int64(51), <-result)
	require.Equal(t, int64(51), <-result)
	require.Equal(t, 1, f.count)
	require.Equal(t, "CANCELLED", f.s.Source.Review.Stage)
}
