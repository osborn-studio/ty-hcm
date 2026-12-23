package service

import (
	"math"
	"regexp"
	"strings"

	"github.com/tx7do/go-utils/trans"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	storeV1 "go-wind-admin/api/gen/go/store/service/v1"
)

// 门店字段校验正则（STO-R17 编码 / STO-R27 电话三种格式）
var (
	storeCodePattern = regexp.MustCompile(`^[A-Za-z0-9-]{2,20}$`)           // 门店编码
	mobilePattern    = regexp.MustCompile(`^1[3-9]\d{9}$`)                  // 手机号
	telephonePattern = regexp.MustCompile(`^0\d{2,3}-?\d{7,8}(-\d{1,4})?$`) // 固话（区号+号码+可选分机）
	hotlinePattern   = regexp.MustCompile(`^[48]00-?\d{3}-?\d{4}$`)         // 400/800 热线
)

// updatableStoreFields 允许经 updateMask 更新的字段白名单（驼峰；code 不可改 STO-R17，qr* 系统字段不可经编辑接口写入）
var updatableStoreFields = map[string]bool{
	"name": true, "status": true, "province": true, "city": true, "district": true,
	"address": true, "longitude": true, "latitude": true, "phone": true,
	"customerServiceQrUrl": true, "remark": true,
}

// validateStoreName 校验门店名称：必填，1～50 字符（STO-R16）
func validateStoreName(name string) error {
	nameLen := len([]rune(name))
	// 长度越界即拦截
	if nameLen < 1 || nameLen > 50 {
		return adminV1.ErrorBadRequest("门店名称长度须为1～50个字符")
	}
	return nil
}

// validateStoreCode 校验门店编码：选填（留空自动生成）；手填须满足编码正则（STO-R17）
func validateStoreCode(code string) error {
	// 留空走自动生成，直接通过
	if code == "" {
		return nil
	}
	// 手填校验格式
	if !storeCodePattern.MatchString(code) {
		return adminV1.ErrorBadRequest("门店编码须为2～20位字母、数字或中划线")
	}
	return nil
}

// validateStorePhone 校验联系电话：手机/固话/400/800 热线三者满足其一（STO-R27）
func validateStorePhone(phone string) error {
	// 任一格式命中即通过
	if mobilePattern.MatchString(phone) || telephonePattern.MatchString(phone) || hotlinePattern.MatchString(phone) {
		return nil
	}
	return adminV1.ErrorBadRequest("请输入正确的手机号或固定电话")
}

// validateStoreGeo 校验经纬度取值范围（STO-R26）
func validateStoreGeo(longitude, latitude float64) error {
	// 经度范围校验
	if longitude < -180 || longitude > 180 {
		return adminV1.ErrorBadRequest("经度取值范围为[-180,180]")
	}
	// 纬度范围校验
	if latitude < -90 || latitude > 90 {
		return adminV1.ErrorBadRequest("纬度取值范围为[-90,90]")
	}
	return nil
}

// validateStoreRegion 校验省市区与详细地址：均必填，详细地址 1～200 字符（STO-R24）
func validateStoreRegion(storeData *storeV1.Store) error {
	// 省市区三级必填
	if storeData.GetProvince() == "" || storeData.GetCity() == "" || storeData.GetDistrict() == "" {
		return adminV1.ErrorBadRequest("省市区不能为空")
	}
	// 详细地址长度校验
	addrLen := len([]rune(storeData.GetAddress()))
	if addrLen < 1 || addrLen > 200 {
		return adminV1.ErrorBadRequest("详细地址长度须为1～200个字符")
	}
	return nil
}

// validateStoreRemark 校验备注：选填，≤200 字符
func validateStoreRemark(remark string) error {
	if len([]rune(remark)) > 200 {
		return adminV1.ErrorBadRequest("备注长度不能超过200个字符")
	}
	return nil
}

// validateStoreStatus 校验状态：更新状态时必须携带合法枚举值
func validateStoreStatus(storeData *storeV1.Store) error {
	if storeData.Status == nil {
		return adminV1.ErrorBadRequest("门店状态不能为空")
	}
	return nil
}

// validateCreateStore 新建门店入参整体校验（服务端最终裁决，STO-R15）
func validateCreateStore(storeData *storeV1.Store) error {
	// 依次执行各字段组校验，任一失败立即返回
	validators := []func() error{
		func() error { return validateStoreName(storeData.GetName()) },
		func() error { return validateStoreCode(storeData.GetCode()) },
		func() error { return validateStoreRegion(storeData) },
		func() error { return validateStoreGeo(storeData.GetLongitude(), storeData.GetLatitude()) },
		func() error { return validateStorePhone(storeData.GetPhone()) },
		func() error { return validateStoreRemark(storeData.GetRemark()) },
	}
	for _, v := range validators {
		if err := v(); err != nil {
			return err
		}
	}
	return nil
}

// normalizeUpdateMaskWith 归一化 mask 路径（蛇形→驼峰）并按给定白名单校验（通用，供门店/优惠券复用）。
// immutableField 非空时命中该字段返回 immutableMsg（如门店 code 不可改）；白名单外字段一律拒绝。
func normalizeUpdateMaskWith(paths []string, allowed map[string]bool, immutableField, immutableMsg string) ([]string, error) {
	// 空 mask 无法确定更新范围，直接拦截
	if len(paths) == 0 {
		return nil, adminV1.ErrorBadRequest("updateMask不能为空")
	}
	normalized := make([]string, 0, len(paths))
	for _, p := range paths {
		np := snakeToCamel(p)
		// 指定的不可变字段优先给出专属文案
		if immutableField != "" && np == immutableField {
			return nil, adminV1.ErrorBadRequest("%s", immutableMsg)
		}
		// 白名单外字段一律拒绝
		if !allowed[np] {
			return nil, adminV1.ErrorBadRequest("不支持更新的字段: %s", p)
		}
		normalized = append(normalized, np)
	}
	return normalized, nil
}

// normalizeUpdateMask 门店编辑 mask 校验（code 不可改 STO-R17，PRD 文案表）。
func normalizeUpdateMask(paths []string) ([]string, error) {
	return normalizeUpdateMaskWith(paths, updatableStoreFields, "code", "门店编码创建后不可修改")
}

// validateUpdateFields 按 mask 校验本次更新涉及字段的取值合法性
// 约定：编辑抽屉整表单提交，地址组字段（province/city/district/address）必须同组出现在 mask 中
func validateUpdateFields(storeData *storeV1.Store, paths []string) error {
	for _, p := range paths {
		if err := validateOneUpdateField(storeData, p); err != nil {
			return err
		}
	}
	return nil
}

// validateOneUpdateField 校验单个更新字段的取值
func validateOneUpdateField(storeData *storeV1.Store, path string) error {
	switch path {
	case "name":
		return validateStoreName(storeData.GetName())
	case "phone":
		return validateStorePhone(storeData.GetPhone())
	case "longitude", "latitude":
		return validateStoreGeo(storeData.GetLongitude(), storeData.GetLatitude())
	case "province", "city", "district", "address":
		return validateStoreRegion(storeData)
	case "remark":
		return validateStoreRemark(storeData.GetRemark())
	case "status":
		return validateStoreStatus(storeData)
	}
	// customerServiceQrUrl 为 OSS 地址透传，无格式校验
	return nil
}

// normalizeStoreGeo 经纬度归一为 6 位小数（STO-R26）
func normalizeStoreGeo(storeData *storeV1.Store) {
	// 经度四舍五入到 6 位
	if storeData.Longitude != nil {
		storeData.Longitude = trans.Ptr(math.Round(storeData.GetLongitude()*1e6) / 1e6)
	}
	// 纬度四舍五入到 6 位
	if storeData.Latitude != nil {
		storeData.Latitude = trans.Ptr(math.Round(storeData.GetLatitude()*1e6) / 1e6)
	}
}

// snakeToCamel 蛇形转小驼峰（customer_service_qr_url → customerServiceQrUrl）；已是驼峰的原样返回
func snakeToCamel(s string) string {
	parts := strings.Split(s, "_")
	// 首段保持原样，其余段首字母大写
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}
