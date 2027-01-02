// Package perstore 在调用方事务内按已核准规则分配永久号，不自行提交、回滚或新建序列。
package perstore

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	// 共用平台的事务和身份模型。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpercounter"
	"go-wind-admin/app/admin/service/internal/per"
)

// 号码分配失败原因。哨兵文本固定，不含企业、序列或人员信息。
var (
	// ErrNumberRule 表示规则的企业、序列键、前缀或位数不合格。
	ErrNumberRule = errors.New("编号规则无效")
	// ErrNoTransaction 表示调用方没有传入事务。
	ErrNoTransaction = errors.New("号码分配必须在调用方事务内执行")
	// ErrSeriesMissing 表示企业序列尚未预建，取号时禁止新建。
	ErrSeriesMissing = errors.New("企业序列不存在")
	// ErrSeriesPolicy 表示企业序列不属于当前核准的编号规则。
	ErrSeriesPolicy = errors.New("企业序列不属于当前核准规则")
	// ErrNumberOverflow 表示序列值超出固定位数或无法继续递增。
	ErrNumberOverflow = errors.New("企业序列号码超出固定位数")
	// ErrSeriesChanged 表示递增时序列状态与锁定读取时不一致。
	ErrSeriesChanged = errors.New("企业序列在取号期间被改动")
)

// 号码域的硬性边界。
const (
	maxNumberWidth   = 19 // int64 的十进制最多 19 位
	staffNumberWidth = 5  // 公司工号固定五位数字
	maxNumberLength  = 64 // 号码同时是业务键，长度上限 64
)

// NumberRule 是已核准的编号规则。
type NumberRule struct {
	TenantID int64  // 企业
	PolicyID int64  // 当前核准的编号规则
	Series   string // 企业序列域
	Prefix   string // 号码前缀，可空
	Width    int    // 数字的固定位数
}

// NextNumber 在调用方事务内锁定企业序列并取下一个号码，失败时不返回号码，也不提交或回滚。
func NextNumber(ctx context.Context, tx *ent.Tx, rule NumberRule) (string, error) {
	series, err := checkNumberRule(rule)
	// 规则不合格时不触碰事务。
	if err != nil {
		return "", err
	}
	if tx == nil {
		return "", ErrNoTransaction
	}
	counter, err := lockSeries(ctx, tx, rule, series)
	if err != nil {
		return "", err
	}
	return issueNumber(ctx, tx, rule, counter)
}

// checkNumberRule 校验号码域格式，返回按业务口径规范化的企业序列键。
func checkNumberRule(rule NumberRule) (string, error) {
	series, err := per.BusinessKey(rule.Series)
	// 企业和规则须为正数标识，序列键须通过业务键校验，前缀须为空或只含 ASCII 大写字母。
	if rule.TenantID < 1 || rule.PolicyID < 1 || err != nil || !uppercasePrefix(rule.Prefix) {
		return "", ErrNumberRule
	}
	// 位数限定 1 到 19，最长号码不得超过业务键长度上限。
	if rule.Width < 1 || rule.Width > maxNumberWidth || len(rule.Prefix)+rule.Width > maxNumberLength {
		return "", ErrNumberRule
	}
	return series, nil
}

// uppercasePrefix 判断前缀是否为空或只含 ASCII 大写字母。
func uppercasePrefix(prefix string) bool {
	for i := 0; i < len(prefix); i++ {
		// 逐字节比较，任何 A 到 Z 以外的字节（包括非 ASCII）都不合格。
		if prefix[i] < 'A' || prefix[i] > 'Z' {
			return false
		}
	}
	return true
}

// formatNumber 把序列值格式化为前缀加固定位数数字，越界时不返回号码。
func formatNumber(rule NumberRule, value int64) (string, error) {
	digits := strconv.FormatInt(value, 10)
	// 序列值须为正、位数不超过固定宽度，且后继值仍能存入 int64。
	if value < 1 || rule.Width < 1 || len(digits) > rule.Width || value == math.MaxInt64 {
		return "", ErrNumberOverflow
	}
	number := rule.Prefix + strings.Repeat("0", rule.Width-len(digits)) + digits
	// 号码同时是业务键，长度和字符须满足业务键要求。
	if _, err := per.BusinessKey(number); len(number) > maxNumberLength || err != nil {
		return "", ErrNumberOverflow
	}
	return number, nil
}

// lockSeries 按企业和序列域锁行读取计数器，并核对当前核准规则；序列不存在时拒绝而不新建。
func lockSeries(ctx context.Context, tx *ent.Tx, rule NumberRule, series string) (*ent.HcmPerCounter, error) {
	counter, err := tx.HcmPerCounter.Query().
		Where(hcmpercounter.TenantID(rule.TenantID), hcmpercounter.SeriesKey(series)).
		ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrSeriesMissing
	}
	if err != nil {
		return nil, fmt.Errorf("锁定企业序列: %w", err)
	}
	// 序列必须属于当前核准的编号规则，规则换版后不得沿旧序列发号。
	if counter.PolicyID != rule.PolicyID {
		return nil, ErrSeriesPolicy
	}
	return counter, nil
}

// issueNumber 格式化当前序列值并递增计数器，递增失败时作废号码。
func issueNumber(ctx context.Context, tx *ent.Tx, rule NumberRule, counter *ent.HcmPerCounter) (string, error) {
	number, err := formatNumber(rule, counter.NextValue)
	if err != nil {
		return "", err
	}
	// 号码只有在计数器递增成功后才算分配。
	if err = advanceSeries(ctx, tx, rule, counter); err != nil {
		return "", err
	}
	return number, nil
}

// advanceSeries 带企业、序列、规则、版本和原值条件递增计数器，影响行数必须恰好为一。
func advanceSeries(ctx context.Context, tx *ent.Tx, rule NumberRule, counter *ent.HcmPerCounter) error {
	affected, err := tx.HcmPerCounter.Update().
		Where(hcmpercounter.ID(counter.ID), hcmpercounter.TenantID(rule.TenantID), hcmpercounter.SeriesKey(counter.SeriesKey),
			hcmpercounter.PolicyID(rule.PolicyID), hcmpercounter.Version(counter.Version), hcmpercounter.NextValue(counter.NextValue)).
		SetNextValue(counter.NextValue + 1).SetVersion(counter.Version + 1).Save(ctx)
	if err != nil {
		return fmt.Errorf("递增企业序列: %w", err)
	}
	// 行锁之下仍应恰好更新一行，否则说明序列状态与读取时不一致。
	if affected != 1 {
		return ErrSeriesChanged
	}
	return nil
}
