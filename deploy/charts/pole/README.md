# Pole Helm Chart

此 Chart 以拆分 workload 部署 Pole Control Plane、Console、Limiter，并在 Kubernetes 内部署 MySQL、GreptimeDB 与 OpenTelemetry Collector。

- 通用安装使用 `values.yaml`。
- 阿里云 ACK 生产基线叠加 `values-aliyun-prod.yaml`。
- 默认引用预先创建的 Kubernetes Secret `pole-runtime-secrets`。
- 生产必须设置 Pole 镜像 SemVer 与 digest。
- 控制面默认使用本集群的 Service 地址登记 Pole MCP。通过 `controlPlane.mcpEndpoint` 可指定客户端可访问的完整 SSE URL，拆分与单进程部署均由控制面负责登记。
- 从含内置工作台的旧版本升级前，若有回滚需要，请备份旧版运行 Secret 和配置数据。新版不读取旧模型凭证。

完整安装、升级、回滚、备份恢复和验收步骤见
`context-kg/technical/Environment/kubernetes-production-sop.md`。
