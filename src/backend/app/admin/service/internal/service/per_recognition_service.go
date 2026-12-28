// 识别限本机受控执行，不传递会话、地址、卡号或填写数据给引擎。
package service

import (
	"context"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perlog"
)

// RecognitionStore 仅在校验当前资料后发图或接收结果。
type RecognitionStore interface {
	Review(context.Context, per.PhotoRequest, per.PhotoReview) (per.PhotoConclusion, error)
	Claim(context.Context, per.PhotoRequest) (per.PhotoLease, error)
	Photo(context.Context, per.PhotoLease) ([]byte, error)
	Finish(context.Context, per.PhotoLease, per.Observation) (per.PhotoHint, error)
}

// localReader 未导出的方法将实现限定在本包，接入引擎需另行代码审查。
type localReader interface {
	recognizeLocal(context.Context, per.PhotoField, []byte) (per.Observation, error)
}

// LocalRecognition 仅由服务启动时选配，未装引擎默认人工。
type LocalRecognition struct {
	Enabled bool          // 本机开关
	Reader  localReader   // 受控的本机实现
	Version string        // 已核准的部署版本
	Timeout time.Duration // 单次执行限时
	Slots   int           // 同时执行上限，零值按一个执行位处理
}

// RecognitionService 同一实例至多执行一个未退出的识别，防止超时后积累原图。
type RecognitionService struct {
	repo   RecognitionStore // 当前资料边界
	config LocalRecognition // 本机策略
	slot   chan struct{}    // 释放前其他请求走人工
}

// errRecognition 不透传识别器、照片、仓储或异常的内容。
var errRecognition = errors.New("照片核验条件已变化，请重新核对")

// NewRecognitionService 只注入受控仓储和本机读取器。
func NewRecognitionService(repo RecognitionStore, cfg LocalRecognition) *RecognitionService {
	return newRecognitionService(repo, cfg, make(chan struct{}, max(1, cfg.Slots)))
}

// newRecognitionService 允许后台任务共享同一组执行位，超时未退出仍继续占位。
func newRecognitionService(repo RecognitionStore, cfg LocalRecognition, slot chan struct{}) *RecognitionService {
	if slot == nil {
		slot = make(chan struct{}, max(1, cfg.Slots))
	}
	return &RecognitionService{repo: repo, config: cfg, slot: slot}
}

// Run 按本机配置选择引擎，请求方不可指定去向或版本。
func (s *RecognitionService) Run(ctx context.Context, j per.PhotoRequest) (per.PhotoHint, error) {
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil || s == nil || s.repo == nil {
		return per.PhotoHint{}, errRecognition
	}
	j.Engine = s.config.version()
	if !j.Valid() {
		return refusedRecognition(ctx)
	}
	// 仅可处理仓储已确认的同一项及当前版本。
	lease, err := s.repo.Claim(ctx, j)
	if err != nil || lease.Job != j || lease.ID <= 0 || lease.Version <= 0 {
		return refusedRecognition(ctx)
	}
	o, code, err := s.observe(ctx, lease)
	if err != nil || ctx.Err() != nil {
		return refusedRecognition(ctx)
	}
	return s.finish(ctx, lease, o, code)
}

// version 版本仅从本机配置取得。
func (c LocalRecognition) version() string {
	if c.Version == "" {
		return "MANUAL"
	}
	return c.Version
}

// refusedRecognition 拒绝路径不暴露引擎或业务错误。
func refusedRecognition(ctx context.Context) (per.PhotoHint, error) {
	_ = perlog.Record(ctx, "REFUSED", errRecognition)
	return per.PhotoHint{}, errRecognition
}

// finish 只由调用方提交一次，工作协程无写库权限。
func (s *RecognitionService) finish(ctx context.Context, l per.PhotoLease, o per.Observation, code string) (per.PhotoHint, error) {
	h, err := s.repo.Finish(ctx, l, o)
	if err != nil {
		return refusedRecognition(ctx)
	}
	if perlog.Record(ctx, code, nil) != nil {
		return per.PhotoHint{}, errRecognition
	}
	return h, nil
}

// observe 先判定人工或停用，再申请受控原件。
func (s *RecognitionService) observe(ctx context.Context, l per.PhotoLease) (per.Observation, string, error) {
	manual := per.Observation{Unavailable: true}
	if l.Manual {
		return manual, "OK", nil
	}
	if !s.config.Enabled || s.config.Reader == nil || s.config.Timeout <= 0 || l.Job.Engine == "MANUAL" {
		return manual, "FAILED", nil
	}
	// 忙时直接降为人工，不额外申请原件。
	if !s.acquire() {
		return manual, "FAILED", nil
	}
	image, err := s.repo.Photo(ctx, l)
	if err != nil || len(image) == 0 || ctx.Err() != nil {
		clear(image)
		<-s.slot
		return manual, "REFUSED", errRecognition
	}
	return s.runLocal(ctx, l.Job.Field, image)
}

// acquire 暂时不可用时不等待或积压原图。
func (s *RecognitionService) acquire() bool {
	select {
	case s.slot <- struct{}{}:
		return true
	default:
		return false
	}
}

// runLocal 不向引擎传递请求上下文，即使引擎忽略取消也按时回到人工。
func (s *RecognitionService) runLocal(parent context.Context, field per.PhotoField, image []byte) (per.Observation, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.config.Timeout)
	defer cancel()
	done := make(chan per.Observation, 1)
	go s.invoke(ctx, field, image, done)
	select {
	case <-parent.Done():
		return per.Observation{}, "REFUSED", errRecognition
	case <-ctx.Done():
	// 即使读数和超时同时到达也要检查限时。
	case o := <-done:
		if ctx.Err() == nil {
			if o.Unavailable {
				return per.Observation{Unavailable: true}, "FAILED", nil
			}
			return o, "OK", nil
		}
	}
	return per.Observation{Unavailable: true}, "TIMEOUT", nil
}

// invoke 及时清除读取缓冲区，崩溃或错误只报告引擎不可用。
func (s *RecognitionService) invoke(ctx context.Context, field per.PhotoField, image []byte, done chan<- per.Observation) {
	var o per.Observation
	defer func() {
		if recover() != nil {
			o = per.Observation{Unavailable: true}
		}
		clear(image)
		<-s.slot
		done <- o
	}()
	// 工作协程只负责读取，禁止写库。
	var err error
	o, err = s.config.Reader.recognizeLocal(ctx, field, image)
	if err != nil {
		o = per.Observation{Unavailable: true}
	}
}

// Review 人工核验与引擎开关无关，也不接受请求方自报比对结果。
func (s *RecognitionService) Review(ctx context.Context, j per.PhotoRequest, d per.PhotoReview) (per.PhotoConclusion, error) {
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil || s == nil || s.repo == nil {
		return per.PhotoConclusion{}, errRecognition
	}
	j.Engine = s.config.version()
	if !j.Valid() {
		return per.PhotoConclusion{}, errRecognition
	}
	// 保存失败不向调用者透出底层资料。
	c, err := s.repo.Review(ctx, j, d)
	if err != nil {
		_ = perlog.Record(ctx, "REFUSED", errRecognition)
		if errors.Is(err, flow.ErrConflict) {
			return per.PhotoConclusion{}, flow.ErrConflict
		}
		return per.PhotoConclusion{}, errRecognition
	}
	if perlog.Record(ctx, "OK", nil) != nil {
		return per.PhotoConclusion{}, errRecognition
	}
	return c, nil
}
