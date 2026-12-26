// PostgreSQL 17 下两份独立模式首次与重复安装实测一致的目录摘要。
package migrations

// per0010TrustedFingerprint 仅对应冻结的 0010，后续扩展阶段另行核准。
const per0010TrustedFingerprint = "cb40405762467b69a5dc6074640c679afc1da1170569bf20ac50047f243cdcb9"

// per0004TrustedFingerprint 对应同一迁移版本的兼容扩展，未启用后续业务约束。
const per0004TrustedFingerprint = "02edb9c1bf71c5c2be8054f69975d10e5854dd498169ce3bd8430d75d1924a46"

// per0005TrustedFingerprint 资料兼容表在两模式重装和历史升级后同构。
const per0005TrustedFingerprint = "acb8726276aa204876e9e7d218228fcf4f098adb5f02315f4683b5085226d17c"

// per0006TrustedFingerprint 期间扩展保留三列席位键，空库和升级重装同构。
const per0006TrustedFingerprint = "716e62418b9f740226b3711ef3f58afb09e9fb12bf1463c448e8a2f366f4c2fd"

// per0007TrustedFingerprint 报到交接扩展的新装、重复安装和旧版升级应同构。
const per0007TrustedFingerprint = "d78e7db62276838e20ae4caace70cc8086ac3ee9eeb23c24e184021fb52405ba"

// per0011TrustedFingerprint 对照两个独立模式的安装摘要，重启前后均须一致。
const per0011TrustedFingerprint = "2953cb26c5626436b5a5a413c15ca1c7241378285a37e489d2151078b2bd08a3"
