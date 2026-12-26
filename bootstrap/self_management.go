package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	specai "github.com/pole-io/specification/source/go/api/v1/ai"

	"github.com/pole-io/pole-server/apis/apiserver"
	"github.com/pole-io/pole-server/apis/observability/history"
	"github.com/pole-io/pole-server/apis/pkg/types"
	storeapi "github.com/pole-io/pole-server/apis/store"
	boot_config "github.com/pole-io/pole-server/bootstrap/config"
	commonlog "github.com/pole-io/pole-server/pkg/common/log"
	"github.com/pole-io/pole-server/pkg/selfmanager"
)

const (
	defaultMCPEndpoint            = "http://127.0.0.1:8090/ai/mcp/v1/sse"
	selfManagementInterval        = 30 * time.Second
	selfManagementStartupAttempts = 3
	selfManagementStartupDelay    = 100 * time.Millisecond
)

type mcpToolSnapshotter interface {
	SnapshotMCPTools(context.Context) ([]*specai.MCPServerTool, error)
}

type selfManagementAudit struct{}

func (selfManagementAudit) Record(_ context.Context, event selfmanager.AuditEvent) error {
	encoded, err := json.Marshal(event)
	if err != nil {
		return err
	}
	history.GetHistory().Record(&types.RecordEntry{
		ResourceType:  types.RMCPServer,
		ResourceName:  event.Name,
		Namespace:     event.Namespace,
		Operator:      selfmanager.SystemActor,
		OperationType: selfManagementOperation(event.Action),
		Detail:        string(encoded),
		Server:        "pole-control-plane",
		HappenTime:    time.Now().UTC(),
	})
	return nil
}

func selfManagementOperation(action selfmanager.Action) types.OperationType {
	switch action {
	case selfmanager.ActionCreate:
		return types.OCreate
	case selfmanager.ActionDelete:
		return types.ODelete
	default:
		return types.OUpdate
	}
}

// StartSelfManagement maintains Pole's own MCP registry projection.
func StartSelfManagement(ctx context.Context, cfg *boot_config.Config, storage storeapi.Store,
	servers []apiserver.Apiserver) error {
	snapshotter := findMCPSnapshotter(servers)
	if snapshotter == nil {
		return fmt.Errorf("pole-self-manager requires the enabled HTTP MCP server")
	}
	manager := selfmanager.NewManager(storage, selfManagementAudit{})
	reconcile := func(trigger string) error {
		tools, err := snapshotter.SnapshotMCPTools(ctx)
		if err != nil {
			return fmt.Errorf("snapshot Pole MCP tools: %w", err)
		}
		desired := selfManagementDesired(cfg, tools, trigger)
		result, err := manager.Reconcile(ctx, desired)
		if err != nil {
			return fmt.Errorf("reconcile Pole MCP registry: %w", err)
		}
		if result.Created+result.Updated+result.Deleted > 0 {
			commonlog.Infof("[SelfManager] reconciled Pole MCP registry: created=%d updated=%d deleted=%d",
				result.Created, result.Updated, result.Deleted)
		}
		return nil
	}
	if err := reconcileSelfManagementStartup(
		ctx, reconcile, selfManagementStartupAttempts, selfManagementStartupDelay,
	); err != nil {
		return err
	}
	go func() {
		ticker := time.NewTicker(selfManagementInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := reconcile("periodic"); err != nil {
					commonlog.Warnf("[SelfManager] reconcile failed: %v", err)
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return nil
}

func reconcileSelfManagementStartup(ctx context.Context, reconcile func(string) error,
	attempts int, delay time.Duration) error {
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		if err := reconcile("startup"); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if attempt == attempts {
			break
		}
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
	return fmt.Errorf("startup reconciliation failed after %d attempts: %w", attempts, lastErr)
}

func findMCPSnapshotter(servers []apiserver.Apiserver) mcpToolSnapshotter {
	for _, server := range servers {
		if provider, ok := server.(mcpToolSnapshotter); ok {
			return provider
		}
	}
	return nil
}

func selfManagementDesired(cfg *boot_config.Config, tools []*specai.MCPServerTool,
	trigger string) selfmanager.DesiredState {
	endpoint := strings.TrimSpace(cfg.Bootstrap.MCP.Endpoint)
	if endpoint == "" {
		endpoint = defaultMCPEndpoint
	}
	return selfmanager.DesiredState{
		Trigger:      trigger,
		ConfiguredBy: "bootstrap",
		MCP: &selfmanager.DesiredMCP{
			Server: &specai.MCPServer{
				Name:           "pole-control-plane",
				Namespace:      "pole-system",
				Description:    "Pole Control Plane 自身管理 MCP",
				Business:       "pole-system",
				Department:     "self-management",
				Protocol:       "sse",
				BackendType:    "address",
				BackendAddress: endpoint,
			},
			Tools: tools,
		},
	}
}
