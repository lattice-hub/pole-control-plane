package console

import consoleconfig "github.com/pole-io/pole-server/pkg/console/config"

// Config 是 Console 模块接受的完整配置。
type Config = consoleconfig.Config
type LoggerOptions = consoleconfig.LoggerOptions

type PoleServer = consoleconfig.PoleServer
type MonitorServer = consoleconfig.MonitorServer
type WebServer = consoleconfig.WebServer
type JWT = consoleconfig.JWT

func DefaultLoggerOptions() LoggerOptions {
	return consoleconfig.DefaultLoggerOptions()
}
