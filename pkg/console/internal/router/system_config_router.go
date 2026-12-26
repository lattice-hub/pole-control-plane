package router

import (
	"github.com/gin-gonic/gin"

	bootstrap "github.com/pole-io/pole-server/pkg/console/config"
	"github.com/pole-io/pole-server/pkg/console/internal/handlers"
	store "github.com/pole-io/pole-server/pkg/console/internal/observer"
	"github.com/pole-io/pole-server/pkg/console/internal/systemsettings"
)

func SystemConfigurationRouter(webSvr *gin.Engine, config *bootstrap.Config, manager *systemsettings.Manager) {
	v1 := webSvr.Group("/system-config/v1")
	v1.Use(handlers.RequireSystemConfigurationAdmin(config))
	v1.GET("/settings", handlers.DescribeSystemConfiguration(config, manager))
	v1.GET("/domains/:component/:domain/draft", handlers.GetSystemConfigurationDomain(config, manager))
	v1.PUT("/domains/:component/:domain/draft", handlers.SaveSystemConfigurationDraft(config, manager))
	v1.POST("/domains/:component/:domain/publish", handlers.PublishSystemConfiguration(config, manager))
	v1.GET("/domains/:component/:domain/releases", handlers.ListSystemConfigurationReleases(manager))
}

func newSystemConfigurationManager(config *bootstrap.Config) (*systemsettings.Manager, error) {
	if config.Store.Name == "" {
		return systemsettings.NewManager(config, systemsettings.NewMemoryRepository())
	}
	repo, err := store.GetStore()
	if err != nil {
		return nil, err
	}
	return systemsettings.NewManager(config, repo)
}
