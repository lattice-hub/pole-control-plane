package systemsettings

import (
	bootstrap "github.com/pole-io/pole-server/pkg/console/config"
	store "github.com/pole-io/pole-server/pkg/console/internal/observer"
	"github.com/pole-io/pole-server/pkg/systemconfig"
)

type Manager struct {
	repo    store.SystemSettingsRepository
	Console systemconfig.EffectiveProvider
}

func NewManager(config *bootstrap.Config, repo store.SystemSettingsRepository) (*Manager, error) {
	provider, err := NewSystemSettingsProvider(config)
	if err != nil {
		return nil, err
	}
	return &Manager{repo: repo, Console: provider}, nil
}
