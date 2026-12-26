// PostgreSQL 17 下两份独立模式首次与重复安装实测一致的目录摘要。
package migrations

// per0010TrustedFingerprint 仅对应冻结的 0010，后续扩展阶段另行核准。
const per0010TrustedFingerprint = "cb40405762467b69a5dc6074640c679afc1da1170569bf20ac50047f243cdcb9"

// per0004TrustedFingerprint 对应同一迁移版本的兼容扩展，未启用后续业务约束。
const per0004TrustedFingerprint = "02edb9c1bf71c5c2be8054f69975d10e5854dd498169ce3bd8430d75d1924a46"

// per0005TrustedFingerprint 资料兼容表在两模式重装和历史升级后同构。
const per0005TrustedFingerprint = "acb8726276aa204876e9e7d218228fcf4f098adb5f02315f4683b5085226d17c"
