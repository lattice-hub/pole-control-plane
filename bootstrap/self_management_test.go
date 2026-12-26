package bootstrap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	specai "github.com/pole-io/specification/source/go/api/v1/ai"

	boot_config "github.com/pole-io/pole-server/bootstrap/config"
)

func TestReconcileSelfManagementStartupRetriesTransientFailure(t *testing.T) {
	attempts := 0
	err := reconcileSelfManagementStartup(context.Background(), func(trigger string) error {
		require.Equal(t, "startup", trigger)
		attempts++
		if attempts == 1 {
			return errors.New("not ready")
		}
		return nil
	}, 3, 0)
	require.NoError(t, err)
	require.Equal(t, 2, attempts)
}

func TestReconcileSelfManagementStartupReturnsContextualPersistentFailure(t *testing.T) {
	err := reconcileSelfManagementStartup(context.Background(), func(string) error {
		return errors.New("not ready")
	}, 2, 0)
	require.EqualError(t, err, "startup reconciliation failed after 2 attempts: not ready")
}

func TestSelfManagementDesiredUsesConfiguredMCPEndpoint(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "pole-server.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte(`
bootstrap:
  mode: control-plane
  mcp:
    endpoint: " https://mcp.pole.example/ai/mcp/v1/sse "
`), 0o600))
	cfg, err := boot_config.Load(configPath)
	require.NoError(t, err)

	tools := []*specai.MCPServerTool{{Name: "list_namespaces", InputSchema: `{"type":"object"}`}}
	desired := selfManagementDesired(cfg, tools, "startup")
	require.Equal(t, "pole-system", desired.MCP.Server.GetNamespace())
	require.Equal(t, "pole-control-plane", desired.MCP.Server.GetName())
	require.Equal(t, "address", desired.MCP.Server.GetBackendType())
	require.Empty(t, desired.MCP.Server.GetReference())
	require.Equal(t, "https://mcp.pole.example/ai/mcp/v1/sse", desired.MCP.Server.GetBackendAddress())
	require.Equal(t, "list_namespaces", desired.MCP.Tools[0].GetName())
}

func TestSelfManagementDesiredDefaultsMCPEndpoint(t *testing.T) {
	desired := selfManagementDesired(&boot_config.Config{}, nil, "startup")
	require.Equal(t, "http://127.0.0.1:8090/ai/mcp/v1/sse", desired.MCP.Server.GetBackendAddress())
}
