// 后台识别在领取和取图前按企业核对全部用途密钥，缺任一种都不领取、不解密。
package data

import "go-wind-admin/app/admin/service/internal/per"

// recognitionItems 后台识别依次用到照片、比对录入值（证件号、姓名、银行卡）和识别结果五种用途。
var recognitionItems = []string{"ASSET", "ID", "NAME", "CARD", "READING"}

// RecognitionMaterials 按企业核对识别用到的每一种用途密钥，缺任一种即返回错误，不指明具体缺项。
func RecognitionMaterials(store SecretRepo, tenant int64) error {
	return store.EntryMaterials(tenant, recognitionItems...)
}

// materials 后台仓储在领取和取图前核对；前景人工核验和提示回读不依赖识别结果用途，不在此限。
func (r RecognitionRepo) materials(j per.PhotoRequest) error {
	if !r.job {
		return nil
	}
	return RecognitionMaterials(r.Store, j.Tenant)
}
