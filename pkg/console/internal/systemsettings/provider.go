package systemsettings

import (
	"strings"

	consoleconfig "github.com/pole-io/pole-server/pkg/console/config"
	"github.com/pole-io/pole-server/pkg/systemconfig"
)

func NewSystemSettingsProvider(cfg *consoleconfig.Config) (systemconfig.EffectiveProvider, error) {
	sources := cfg.SystemConfigSources.Clone()
	if cfg.ObservabilityQuery.Provider == "" {
		sources.MarkCompiledDefault("observabilityQuery.provider")
	}
	if cfg.ObservabilityQuery.Database == "" {
		sources.MarkCompiledDefault("observabilityQuery.database")
	}
	if cfg.ObservabilityQuery.Timeout == "" {
		sources.MarkCompiledDefault("observabilityQuery.timeout")
	}
	observability := func() observabilityValues {
		value := cfg.ObservabilityQuery.Normalize()
		return observabilityValues{
			provider: value.Provider, endpoint: value.Endpoint,
			database: value.Database, timeout: value.Timeout,
		}
	}
	registrations := []systemconfig.Registration{
		consoleSetting("console.logger.level", "logging", "日志级别", "logger.level", systemconfig.ValueTypeString, systemconfig.RestartRequired, systemconfig.SensitivityPublic, func() any { return cfg.Logger.Level }),
		consoleSetting("console.logger.rotation_max_size", "logging", "单文件大小上限", "logger.RotationMaxSize", systemconfig.ValueTypeInteger, systemconfig.RestartRequired, systemconfig.SensitivityPublic, func() any { return cfg.Logger.RotationMaxSize }),
		consoleSetting("console.logger.rotation_max_age", "logging", "日志保留天数", "logger.RotationMaxAge", systemconfig.ValueTypeInteger, systemconfig.RestartRequired, systemconfig.SensitivityPublic, func() any { return cfg.Logger.RotationMaxAge }),
		consoleSetting("console.web.mode", "runtime", "Web 运行模式", "webServer.mode", systemconfig.ValueTypeString, systemconfig.RestartRequired, systemconfig.SensitivityPublic, func() any { return cfg.WebServer.Mode }),
		consoleSetting("console.web.listen_ip", "runtime", "监听地址", "webServer.listenIP", systemconfig.ValueTypeString, systemconfig.RestartRequired, systemconfig.SensitivityInternal, func() any { return cfg.WebServer.ListenIP }),
		consoleSetting("console.web.listen_port", "runtime", "监听端口", "webServer.listenPort", systemconfig.ValueTypeInteger, systemconfig.RestartRequired, systemconfig.SensitivityPublic, func() any { return cfg.WebServer.ListenPort }),
		consoleSetting("console.web.jwt.expired", "auth", "登录会话有效期", "webServer.jwt.expired", systemconfig.ValueTypeInteger, systemconfig.RestartRequired, systemconfig.SensitivityPublic, func() any { return cfg.WebServer.JWT.Expired }),
		consoleSetting("console.web.jwt.secret_key", "auth", "登录会话签名密钥", "webServer.jwt.secretKey", systemconfig.ValueTypeSecret, systemconfig.BootstrapOnly, systemconfig.SensitivitySecret, func() any { return cfg.WebServer.JWT.SecretKey }),
		consoleSetting("console.web.main_user", "auth", "主账号", "webServer.mainUser", systemconfig.ValueTypeString, systemconfig.RestartRequired, systemconfig.SensitivityInternal, func() any { return cfg.WebServer.MainUser }),
		consoleSetting("console.pole_server.address", "upstream", "Pole Server 地址", "poleServer.address", systemconfig.ValueTypeString, systemconfig.BootstrapOnly, systemconfig.SensitivityInternal, func() any { return cfg.PoleServer.Address }),
		consoleSetting("console.monitor_server.address", "upstream", "监控服务地址", "monitorServer.address", systemconfig.ValueTypeString, systemconfig.RestartRequired, systemconfig.SensitivityInternal, func() any { return cfg.MonitorServer.Address }),
		consoleSetting("console.features", "runtime", "功能开关", "futures", systemconfig.ValueTypeList, systemconfig.RestartRequired, systemconfig.SensitivityPublic, func() any { return splitFeatures(cfg.Futures) }),
		consoleSetting("console.store.name", "storage", "观测存储插件", "store.name", systemconfig.ValueTypeString, systemconfig.BootstrapOnly, systemconfig.SensitivityInternal, func() any { return cfg.Store.Name }),
		consoleSetting("console.store.db_user", "storage", "观测数据库账号", "store.option.master.dbUser", systemconfig.ValueTypeString, systemconfig.BootstrapOnly, systemconfig.SensitivityInternal, func() any { return systemconfig.LookupValue(cfg.Store.Option, "master", "dbUser") }),
		consoleSetting("console.store.db_password", "storage", "观测数据库密码", "store.option.master.dbPwd", systemconfig.ValueTypeSecret, systemconfig.BootstrapOnly, systemconfig.SensitivitySecret, func() any { return systemconfig.LookupValue(cfg.Store.Option, "master", "dbPwd") }),
		consoleSetting("console.store.db_address", "storage", "观测数据库地址", "store.option.master.dbAddr", systemconfig.ValueTypeString, systemconfig.BootstrapOnly, systemconfig.SensitivityInternal, func() any { return systemconfig.LookupValue(cfg.Store.Option, "master", "dbAddr") }),
		consoleSetting("console.observability.provider", "observability", "观测查询提供方", "observabilityQuery.provider", systemconfig.ValueTypeString, systemconfig.RestartRequired, systemconfig.SensitivityPublic, func() any { return observability().provider }),
		consoleSetting("console.observability.endpoint", "observability", "观测查询地址", "observabilityQuery.endpoint", systemconfig.ValueTypeString, systemconfig.RestartRequired, systemconfig.SensitivityInternal, func() any { return observability().endpoint }),
		consoleSetting("console.observability.database", "observability", "观测数据库", "observabilityQuery.database", systemconfig.ValueTypeString, systemconfig.RestartRequired, systemconfig.SensitivityInternal, func() any { return observability().database }),
		consoleSetting("console.observability.timeout", "observability", "观测查询超时", "observabilityQuery.timeout", systemconfig.ValueTypeDuration, systemconfig.RestartRequired, systemconfig.SensitivityPublic, func() any { return observability().timeout }),
	}
	systemconfig.ApplyEditPolicies(registrations, consoleSystemSettingPolicies())
	return systemconfig.NewRegistry(registrations, sources)
}

func consoleSystemSettingPolicies() map[string]systemconfig.EditPolicy {
	required := systemconfig.Validation{Required: true}
	positive := func(min, max int64) systemconfig.Validation {
		return systemconfig.Validation{Required: true, MinInteger: &min, MaxInteger: &max}
	}
	duration := func(min, max string) systemconfig.Validation {
		return systemconfig.Validation{Required: true, MinDuration: min, MaxDuration: max}
	}
	locked := func(reason, description string) systemconfig.EditPolicy {
		return systemconfig.EditPolicy{Reason: reason, Description: description}
	}
	restart := func(description string, validation systemconfig.Validation) systemconfig.EditPolicy {
		return systemconfig.EditPolicy{
			Editable: true, Reason: "发布后进入待重启状态", Description: description, Validation: validation,
		}
	}
	return map[string]systemconfig.EditPolicy{
		"console.logger.level": restart("Console 日志级别。", systemconfig.Validation{
			Required: true, Options: []string{"debug", "info", "warn", "error"},
		}),
		"console.logger.rotation_max_size": restart("单个日志文件的最大大小，单位 MB。", positive(1, 10240)),
		"console.logger.rotation_max_age":  restart("日志文件保留天数。", positive(1, 3650)),

		"console.web.mode":        locked("Web 运行模式属于进程装配边界", "决定 Console HTTP 服务如何启动。"),
		"console.web.listen_ip":   locked("监听地址由 Kubernetes 网络与探针共同约束", "修改后需要同步 Deployment、Service 与探针。"),
		"console.web.listen_port": locked("监听端口由 Kubernetes Service 与探针共同约束", "修改后需要同步 Deployment、Service 与 Gateway。"),
		"console.features":        restart("Console 功能开关列表。", systemconfig.Validation{}),

		"console.web.jwt.expired":    restart("登录会话有效期，单位秒。", positive(60, 2592000)),
		"console.web.jwt.secret_key": locked("会话签名密钥需要双密钥轮换", "建立 old/new key 验证窗口前只能通过部署 Secret 修改。"),
		"console.web.main_user":      locked("主账号属于身份自举边界", "主账号通过认证管理维护，不能在系统配置中重命名。"),

		"console.pole_server.address":    locked("Pole Server 地址属于 Console 自举连接", "Console 必须先连接 Pole Server 才能提供系统配置页面。"),
		"console.monitor_server.address": restart("Console 访问兼容监控服务的地址。", systemconfig.Validation{Format: "host-port"}),

		"console.store.name":        locked("观测存储插件属于自举岛", "存储插件在系统配置仓库之前初始化。"),
		"console.store.db_user":     locked("观测数据库账号属于自举连接", "数据库凭证由部署配置提供。"),
		"console.store.db_password": locked("观测数据库密码属于自举 Secret", "数据库凭证由部署 Secret 提供。"),
		"console.store.db_address":  locked("观测数据库地址属于自举连接", "数据库连接在系统配置仓库之前初始化。"),

		"console.observability.provider": restart("可观测查询 Provider。", systemconfig.Validation{
			Required: true, Options: []string{"greptimedb", "prometheus"},
		}),
		"console.observability.endpoint": restart("可观测查询服务的 HTTP 地址。", systemconfig.Validation{Required: true, Format: "url"}),
		"console.observability.database": restart("可观测查询使用的数据库或 catalog。", required),
		"console.observability.timeout":  restart("单次可观测查询超时。", duration("1s", "5m")),
	}
}

type observabilityValues struct {
	provider string
	endpoint string
	database string
	timeout  string
}

func consoleSetting(key, domain, label, sourcePath string, valueType systemconfig.ValueType,
	applyMode systemconfig.ApplyMode, sensitivity systemconfig.Sensitivity, value func() any) systemconfig.Registration {
	return systemconfig.Registration{
		Definition: systemconfig.SettingDefinition{
			Key: key, Component: systemconfig.ComponentConsole, Domain: domain, Label: label,
			ValueType: valueType, ApplyMode: applyMode, Sensitivity: sensitivity, Owner: "pole-console",
		},
		SourcePath: sourcePath,
		Value:      value,
	}
}

func splitFeatures(value string) []string {
	if strings.TrimSpace(value) == "" {
		return []string{}
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if feature := strings.TrimSpace(part); feature != "" {
			result = append(result, feature)
		}
	}
	return result
}
