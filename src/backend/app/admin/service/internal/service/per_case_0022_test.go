// 用进程内合成读数模拟关闭、故障和超时，既不联网也不使用真实资料。
package service

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
)

// job22 模拟当前单据和字段版本。
func job22() per.PhotoRequest {
	return per.PhotoRequest{Tenant: 1, Book: 2, Revision: 3, Generation: 4,
		PhotoVersion: per.PhotoVersion{Asset: 5, Edition: 6, Field: per.IDName, Basis: strings.Repeat("a", 64)}}
}

// repo22 只模拟真实仓储的取图和提交边界。
type repo22 struct {
	manual bool // 非居民证件
	denied bool // 已撤权
	reads  int  // 审计次数
	writes int  // 生效的比对次数
}

// Claim 记录本次许可的识别方式。
func (r *repo22) Claim(_ context.Context, j per.PhotoRequest) (per.PhotoLease, error) {
	return per.PhotoLease{Job: j, ID: 7, Version: 1, Manual: r.manual}, nil
}

// Photo 只提供合成字节。
func (r *repo22) Photo(context.Context, per.PhotoLease) ([]byte, error) {
	if r.denied {
		return nil, errors.New("合成拒绝原文")
	}
	r.reads++
	return []byte("synthetic-photo"), nil
}

// Finish 模拟由仓储锁定当前填写内容后才比对。
func (r *repo22) Finish(_ context.Context, l per.PhotoLease, o per.Observation) (per.PhotoHint, error) {
	r.writes++
	return (per.PhotoTarget{Field: l.Job.Field, OtherDocument: r.manual, Value: "合成人"}).Compare(o)
}

// reader22 只接收图像和字段，无法通过服务配置指向外部地址。
type reader22 func(context.Context, per.PhotoField, []byte) (per.Observation, error)

// recognizeLocal 仅供单元测试的进程内实现。
func (r reader22) recognizeLocal(ctx context.Context, f per.PhotoField, b []byte) (per.Observation, error) {
	return r(ctx, f, b)
}

// synthetic22 记录引擎调用，核查只送规定字节和匹配项。
func synthetic22(ctx context.Context, f per.PhotoField, b []byte) (per.Observation, error) {
	if _, ok := ctx.Deadline(); !ok || f != per.IDName || !bytes.Equal(b, []byte("synthetic-photo")) {
		return per.Observation{}, errors.New("入参越界")
	}
	return per.Observation{Text: "合成人"}, nil
}

// TestPER0022Local 本地识别失败转人工，外部实现无法直接注入接口。
func TestPER0022Local(t *testing.T) {
	r := &repo22{}
	cfg := LocalRecognition{Enabled: true, Reader: reader22(synthetic22), Timeout: time.Second, Version: "synthetic-1"}
	svc := NewRecognitionService(r, cfg)
	h, err := svc.Run(t.Context(), job22())
	if err != nil || h.Result != per.Same || r.reads != 1 || r.writes != 1 {
		t.Fatal("本机正常路径失败")
	}
	r.denied = true
	h, err = svc.Run(t.Context(), job22())
	if err == nil || strings.Contains(err.Error(), "合成") || h.Result != "" || r.writes != 1 {
		t.Fatal("失权仍返回或泄露")
	}
}

// TestPER0022Disabled 停用、缺少限时和非居民证件均不取照片。
func TestPER0022Disabled(t *testing.T) {
	for i := range 4 {
		r := &repo22{manual: i == 1}
		cfg := disabled22(i)
		h, err := NewRecognitionService(r, cfg).Run(t.Context(), job22())
		if err != nil || h.Result != per.NoReading || h.Reminder() != "" || r.reads != 0 || r.writes != 1 {
			t.Fatal("人工仍取照片")
		}
		if i == 1 && !strings.Contains(h.Instruction(), "实物") {
			t.Fatal("护照未提示实物核对")
		}
	}
}

// disabled22 逐一设置手动、停用或缺少配置的路径。
func disabled22(i int) LocalRecognition {
	cfg := LocalRecognition{Enabled: i > 0, Reader: reader22(synthetic22), Timeout: time.Second, Version: "synthetic-1"}
	if i == 2 {
		cfg.Reader = nil
	}
	if i == 3 {
		cfg.Timeout = 0
	}
	return cfg
}

// TestPER0022Failure 错误、异常中断均收敛为人工，不将原文当错误返回。
func TestPER0022Failure(t *testing.T) {
	for _, panics := range []bool{false, true} {
		engine := reader22(func(context.Context, per.PhotoField, []byte) (per.Observation, error) {
			if panics {
				panic("合成敏感原文")
			}
			return per.Observation{Text: "合成人"}, errors.New("合成敏感原文")
		})
		// 验证正常异常和崩溃均不外露底层错误。
		r := &repo22{}
		cfg := LocalRecognition{Enabled: true, Reader: engine, Version: "synthetic", Timeout: time.Second}
		h, err := NewRecognitionService(r, cfg).Run(t.Context(), job22())
		if err != nil || h.Result != per.NoReading || r.writes != 1 {
			t.Fatal("引擎失败未转人工")
		}
	}
}

// TestPER0022Timeout 故意让引擎不遵守取消，必须按时返回且迟到读数不能再次保存。
func TestPER0022Timeout(t *testing.T) {
	release := make(chan struct{})
	engine := reader22(func(context.Context, per.PhotoField, []byte) (per.Observation, error) {
		<-release
		return per.Observation{Text: "合成人"}, nil
	})
	r := &repo22{}
	cfg := LocalRecognition{Enabled: true, Reader: engine, Version: "synthetic", Timeout: 20 * time.Millisecond}
	svc := NewRecognitionService(r, cfg)
	// 看门计时器避免错误实现无限阻塞用例。
	watchdog := time.AfterFunc(2*time.Second, func() { close(release) })
	h, err := svc.Run(t.Context(), job22())
	if !watchdog.Stop() {
		t.Fatal("超时未生效")
	}
	close(release)
	if err != nil || h.Result != per.NoReading || r.writes != 1 {
		t.Fatal("迟到结果污染状态")
	}
}

// Review 测试仓储只接受配置版本和显式操作。
func (r *repo22) Review(_ context.Context, j per.PhotoRequest, d per.PhotoReview) (per.PhotoConclusion, error) {
	if r.denied || j.Engine != "synthetic" || d.Choice != "PASS" {
		return per.PhotoConclusion{}, errors.New("合成敏感原因")
	}
	return per.PhotoConclusion{PhotoVersion: j.PhotoVersion, Choice: d.Choice}, nil
}

// TestPER0022HR 停用识别仍可核实，不能以请求中的引擎版本切换比对依据。
func TestPER0022HR(t *testing.T) {
	repo := &repo22{}
	svc := NewRecognitionService(repo, LocalRecognition{Version: "synthetic"})
	j := job22()
	j.Engine = "untrusted"
	d := per.PhotoReview{RequestKey: "review-22", Choice: "PASS", Checked: true}
	got, err := svc.Review(t.Context(), j, d)
	if err != nil || got.Choice != "PASS" || repo.reads != 0 {
		t.Fatal("停用时人工核实受阻")
	}
	// 模拟权限撤销并检查错误回显。
	repo.denied = true
	if _, err = svc.Review(t.Context(), j, d); err == nil || strings.Contains(err.Error(), "敏感") {
		t.Fatal("权限错误回显")
	}
}

// TestPER0022NoNetwork 配置中的地址不能当作引擎版本，未装本机引擎时不取图。
func TestPER0022NoNetwork(t *testing.T) {
	r := &repo22{}
	cfg := LocalRecognition{Enabled: true, Reader: reader22(synthetic22), Timeout: time.Second, Version: "https://invalid.example"}
	if _, err := NewRecognitionService(r, cfg).Run(t.Context(), job22()); err == nil || r.reads != 0 || r.writes != 0 {
		t.Fatal("可用配置把本地识别改成外发")
	}
}
