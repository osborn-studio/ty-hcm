// 受控 PDF 按完整文档及页面结构验证。禁用外部网络和用户配置。
package per

import (
	"bytes"
	"sync"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// disablePDFConfig 初始化一次，读取材料不能创建用户配置目录。
var disablePDFConfig = sync.OnceFunc(api.DisableConfigDir)

// materialPDF 结构必须包含可访问的页树，拒绝加密、嵌套附件和自动动作。
func materialPDF(raw []byte) bool {
	if !bytes.HasPrefix(raw, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(raw), []byte("%%EOF")) {
		return false
	}
	disablePDFConfig()
	cfg := model.NewDefaultConfiguration()
	cfg.Offline = true
	cfg.ValidationMode = model.ValidationStrict
	// 限制解码资源，防止以超大元数据代替正常材料。
	cfg.Limits.MaxDecodeBytes = 100 << 20
	cfg.Limits.MaxStreamBytes = MaterialLimit
	cfg.Limits.MaxObjectCount = 200000
	doc, err := api.ReadAndValidate(bytes.NewReader(raw), cfg)
	if err != nil || doc == nil || doc.Encrypt != nil || doc.PageCount < 1 {
		return false
	}
	return doc.Names["EmbeddedFiles"] == nil && doc.Names["JavaScript"] == nil && doc.RootDict["OpenAction"] == nil && doc.RootDict["AA"] == nil
}
