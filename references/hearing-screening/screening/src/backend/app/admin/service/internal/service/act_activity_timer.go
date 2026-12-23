package service

import (
	"context"
	"time"

	appViewer "go-wind-admin/pkg/entgo/viewer"

	"go-wind-admin/app/admin/service/internal/data/ent/actactivity"
)

// cstTimer 北京时区（活动状态机以北京 00:00 为日切边界）
var cstTimer = time.FixedZone("CST", 8*3600)

// RunActivityStatusTransition 扫描并执行活动状态机自动流转（ACT-R03，每天北京 00:00 触发一次）。
//   - 已发布 + start_date ≤ 今天 0 点 -> 进行中（startDate 当天开始进行）
//   - 进行中 + end_date < 今天 0 点 -> 已结束（endDate 当天全天进行中，次日 0 点结束）
//
// 条件更新 WHERE status=from（affected=0 跳过已关闭/手动改，RR-TIMER-01）。
func (s *ActivityService) RunActivityStatusTransition(ctx context.Context) {
	today0 := todayMidnightCST()
	// 已发布 -> 进行中
	pubIds, err := s.activityRepo.ListByStatusAndDate(ctx, actactivity.StatusPublished, "start_date", today0)
	if err != nil {
		s.log.Errorf("定时扫描已发布活动失败: %s", err.Error())
	} else {
		s.batchTransition(ctx, pubIds, actactivity.StatusPublished, actactivity.StatusInProgress, "PUBLISHED->IN_PROGRESS")
	}
	// 进行中 -> 已结束（end_date < 今天 0 点）
	endIds, err := s.activityRepo.ListByStatusAndDate(ctx, actactivity.StatusInProgress, "end_date", today0)
	if err != nil {
		s.log.Errorf("定时扫描进行中活动失败: %s", err.Error())
	} else {
		s.batchTransition(ctx, endIds, actactivity.StatusInProgress, actactivity.StatusEnded, "IN_PROGRESS->ENDED")
	}
}

// batchTransition 批量条件流转一批活动；逐条 TransitionByTimer 维持条件更新语义，失败记录明细
func (s *ActivityService) batchTransition(ctx context.Context, ids []uint32, from, to actactivity.Status, tag string) {
	for _, id := range ids {
		// 条件更新 WHERE status=from，affected=0 跳过已被关闭/手动改的（RR-TIMER-01）
		if _, err := s.activityRepo.TransitionByTimer(ctx, id, from, to); err != nil {
			s.log.Errorf("流转活动 %d %s 失败: %s", id, tag, err.Error())
		}
	}
}

// StartStatusTransitionLoop 启动活动状态机定时流转（每天北京 00:00 一次，自包含 goroutine）。
// 跨租户扫描需 SystemViewer 上下文（绕过 TenantPrivacy）。服务启动时由 rest_server 调用一次。
func (s *ActivityService) StartStatusTransitionLoop(ctx context.Context) {
	go func() {
		// SystemViewer：定时任务跨租户扫描全部活动，其取消跟随父 ctx
		sysCtx := appViewer.NewSystemViewerContext(ctx)
		s.log.Info("活动状态机定时流转已启动（每天北京 00:00）")
		s.runMidnightLoop(sysCtx)
	}()
}

// runMidnightLoop 循环等待下一个北京 00:00 触发扫描；ctx 取消即退出
func (s *ActivityService) runMidnightLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			s.log.Info("活动状态机定时流转停止")
			return
		case <-time.After(untilNextMidnightCST(time.Now())):
			s.RunActivityStatusTransition(ctx)
		}
	}
}

// untilNextMidnightCST 计算当前时刻到下一个北京 00:00 的等待时长
func untilNextMidnightCST(now time.Time) time.Duration {
	t := now.In(cstTimer)
	// 下一个北京 0 点（Date 自动处理 day 溢出为次日）
	next0 := time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, cstTimer)
	return time.Until(next0)
}

// todayMidnightCST 返回北京时区今天 00:00（状态机日期边界比较基准）
func todayMidnightCST() time.Time {
	t := time.Now().In(cstTimer)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, cstTimer)
}
