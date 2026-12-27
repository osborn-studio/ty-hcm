// 服务测试模拟投递后失联、确认失败和锁失效，不借助真实外部服务。
package service

import (
	"context"
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
)

// purgeFake56 只允许在本次任务取得的独占对象锁中查询、发送和记账。
type purgeFake56 struct {
	locked   bool            // 当前对象锁
	pause    bool            // 发送前新增阻碍
	action   per.PurgeAction // 上次已提交状态
	proof    per.PurgeResult // 模拟对象返回
	fail     bool            // 模拟回执写入失败
	sends    int             // 发送次数
	checks   int             // 查证次数
	receipts int             // 实际登记次数
}

// key56 模拟同一密文的不可变身份。
func key56() per.PurgeKey {
	return per.PurgeKey{Tenant: 1, ID: 3, UID: "synthetic", Item: "ASSET", Epoch: 1}
}

// lock 同一锁覆盖两个事务和中间的删除或查证。
func (f *purgeFake56) lock(ctx context.Context, k per.PurgeKey, run func(context.Context) error) error {
	if k != key56() || f.locked {
		return errors.New("synthetic-lock")
	}
	f.locked = true
	defer func() { f.locked = false }()
	return run(ctx)
}

// Prepare 首次登记，后续只能查证。
func (f *purgeFake56) Prepare(_ context.Context, k per.PurgeKey) (per.PurgeOrder, error) {
	if !f.locked {
		return per.PurgeOrder{}, errors.New("synthetic-lock")
	}
	order := per.PurgeOrder{Key: k, Object: "synthetic", Version: 3, Size: 1, Digest: "synthetic", Action: f.action}
	if f.action == per.PurgeSend {
		f.action = per.PurgeCheck
	}
	return order, nil
}

// BeforeSend 发送前重新复核。
func (f *purgeFake56) BeforeSend(context.Context, per.PurgeOrder) error {
	if f.pause || !f.locked {
		return errors.New("synthetic-blocked")
	}
	return nil
}

// Confirm 允许恢复到可重判状态或确认已消失，不允许依据超时确认。
func (f *purgeFake56) Confirm(_ context.Context, _ per.PurgeOrder, result per.PurgeResult) error {
	if !f.locked || f.fail {
		return errors.New("synthetic-receipt")
	}
	if result == per.PurgeRefused {
		f.action = per.PurgeSend
		return nil
	}
	if result != per.PurgeAbsent {
		panic("为未知结果提交回执")
	}
	// 只给已确认消失的对象记一次。
	f.receipts++
	f.action = per.PurgeDone
	return nil
}

// Erase 模拟已发出但不能证明成功。
func (f *purgeFake56) Erase(_ context.Context, o per.PurgeOrder) (per.PurgeResult, error) {
	if !f.locked || o.Action != per.PurgeSend {
		panic("没有发送依据")
	}
	f.sends++
	return f.proof, nil
}

// Probe 只查原对象。
func (f *purgeFake56) Probe(_ context.Context, o per.PurgeOrder) (per.PurgeResult, error) {
	if !f.locked || o.Action != per.PurgeCheck {
		panic("未锁定旧请求")
	}
	f.checks++
	return f.proof, nil
}

// TestPER0056Unknown 失联、对象仍在以及回执失败后不得再次发送。
func TestPER0056Unknown(t *testing.T) {
	f := &purgeFake56{action: per.PurgeSend}
	svc := PurgeService{Store: f, Objects: f, WithLock: f.lock}
	run := func() error { return svc.Run(t.Context(), key56()) }
	sent, probe := run(), run()
	if sent == nil || probe == nil || f.sends != 1 || f.checks != 1 || f.receipts != 0 {
		t.Fatal("未知状态重复发送或认作成功")
	}
	f.proof = per.PurgeAbsent
	f.fail = true
	if run() == nil || f.receipts != 0 {
		t.Fatal("未记账即确认")
	}
	f.fail = false
	// 查证补记后重复投递只返回原结果。
	retry, repeat := run(), run()
	if retry != nil || repeat != nil || f.receipts != 1 || f.sends != 1 || f.checks != 3 || f.locked {
		t.Fatal("重试未准确记账")
	}
}

// TestPER0056Lock 失去锁或出现新阻碍必须在实际删除前停办。
func TestPER0056Lock(t *testing.T) {
	f := &purgeFake56{action: per.PurgeSend, pause: true, proof: per.PurgeAbsent}
	svc := PurgeService{Store: f, Objects: f}
	if svc.Run(t.Context(), key56()) == nil {
		t.Fatal("空锁放行")
	}
	svc.WithLock = f.lock
	if svc.Run(t.Context(), key56()) == nil || f.sends != 0 || f.action != per.PurgeSend {
		t.Fatal("有争议仍发送或未封止未发请求")
	}
	// 障碍消除后允许重新核定。
	f.pause = false
	if svc.Run(t.Context(), key56()) != nil || f.sends != 1 || f.receipts != 1 {
		t.Fatal("未重判")
	}
}

// TestPER0056Refused 失联后先查到旧投递已明确拒绝且封止，下一轮才可按新投递发送。
func TestPER0056Refused(t *testing.T) {
	f := &purgeFake56{action: per.PurgeCheck, proof: per.PurgeRefused}
	svc := PurgeService{WithLock: f.lock, Store: f, Objects: f}
	if svc.Run(t.Context(), key56()) == nil || f.sends != 0 || f.checks != 1 || f.receipts != 0 {
		t.Fatal("查证轮越权删除")
	}
	f.proof = per.PurgeAbsent
	if svc.Run(t.Context(), key56()) != nil || f.sends != 1 || f.checks != 1 || f.receipts != 1 {
		t.Fatal("旧请求已封止仍无法重判")
	}
}
