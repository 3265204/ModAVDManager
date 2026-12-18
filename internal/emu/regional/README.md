# 语言、区域和时区

**入口：** [regional.go](regional.go)。区域选择、持久化与客体应用规则在 regional.go；分别从 Choices、Save、ApplyZoneOnce 进入。

**边界：** 不负责宿主系统语言或整机启动。

**验证：** 本包测试从 [regional_test.go](regional_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/regional`；Windows 专属测试需在 Windows 运行。
