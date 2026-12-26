package selfmanager_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	specai "github.com/pole-io/specification/source/go/api/v1/ai"

	"github.com/pole-io/pole-server/pkg/selfmanager"
)

func TestManagerReconcileCreatesOwnMCPAggregate(t *testing.T) {
	t.Parallel()

	store := newMemoryStore()
	audit := &memoryAuditSink{}
	manager := selfmanager.NewManager(store, audit)

	result, err := manager.Reconcile(context.Background(), selfmanager.DesiredState{
		Trigger:      "startup",
		ConfiguredBy: "admin",
		MCP: &selfmanager.DesiredMCP{
			Server: &specai.MCPServer{
				Name:           " pole-control-plane ",
				Namespace:      " default ",
				Description:    " Pole 自身 MCP ",
				Protocol:       " sse ",
				BackendType:    " address ",
				BackendAddress: " http://pole-server:8090/ai/mcp/v1/sse ",
			},
			Tools: []*specai.MCPServerTool{{
				Name:        " list_namespaces ",
				Description: " 查询命名空间 ",
				InputSchema: `{"properties":{},"type":"object"}`,
			}},
		},
	})
	require.NoError(t, err)
	require.Equal(t, 1, result.Created)
	require.Equal(t, 0, result.Updated)
	require.Equal(t, 0, result.Deleted)
	require.Equal(t, 0, result.Unchanged)

	server, err := store.GetMCPServerByName("pole-control-plane", "default")
	require.NoError(t, err)
	require.Len(t, server.Id, 32)
	require.Len(t, server.Revision, 32)
	require.Equal(t, "http://pole-server:8090/ai/mcp/v1/sse", server.BackendAddress)

	tools, err := store.GetMCPServerToolsByServerID(server.Id)
	require.NoError(t, err)
	require.Len(t, tools, 1)
	require.Len(t, tools[0].Id, 32)
	require.Equal(t, server.Id, tools[0].McpServerId)
	require.Equal(t, "list_namespaces", tools[0].Name)

	require.Equal(t, []selfmanager.AuditEvent{{
		Actor:         selfmanager.SystemActor,
		Trigger:       "startup",
		ConfiguredBy:  "admin",
		ResourceKind:  selfmanager.ResourceMCPServer,
		Namespace:     "default",
		Name:          "pole-control-plane",
		ResourceID:    server.Id,
		Action:        selfmanager.ActionCreate,
		AfterRevision: server.Revision,
	}}, audit.events)
}

func TestManagerReconcileKeepsMCPStableAndConvergesToolDrift(t *testing.T) {
	t.Parallel()

	store := newMemoryStore()
	audit := &memoryAuditSink{}
	manager := selfmanager.NewManager(store, audit)
	initial := selfmanager.DesiredState{
		Trigger: "startup",
		MCP: &selfmanager.DesiredMCP{
			Server: &specai.MCPServer{
				Name:           "pole-control-plane",
				Namespace:      "default",
				Description:    "Pole MCP",
				Protocol:       "sse",
				BackendType:    "address",
				BackendAddress: "http://pole-server:8090/ai/mcp/v1/sse",
			},
			Tools: []*specai.MCPServerTool{
				{Name: "list_namespaces", InputSchema: `{"type":"object"}`},
				{Name: "stale_tool", InputSchema: `{"type":"object"}`},
			},
		},
	}
	_, err := manager.Reconcile(context.Background(), initial)
	require.NoError(t, err)
	serverBefore, err := store.GetMCPServerByName("pole-control-plane", "default")
	require.NoError(t, err)
	toolsBefore, err := store.GetMCPServerToolsByServerID(serverBefore.Id)
	require.NoError(t, err)
	toolIDs := map[string]string{}
	for _, tool := range toolsBefore {
		toolIDs[tool.Name] = tool.Id
	}

	audit.events = nil
	second, err := manager.Reconcile(context.Background(), initial)
	require.NoError(t, err)
	require.Equal(t, selfmanager.Result{Unchanged: 1}, second)
	require.Empty(t, audit.events)

	changed := initial
	changed.Trigger = "periodic"
	changed.MCP = &selfmanager.DesiredMCP{
		Server: cloneMCPServer(initial.MCP.Server),
		Tools: []*specai.MCPServerTool{
			{Name: "list_namespaces", Description: "新的描述", InputSchema: `{ "type": "object" }`},
			{Name: "list_mcp_servers", InputSchema: `{"type":"object"}`},
		},
	}
	changed.MCP.Server.BackendAddress = "https://mcp.pole.example/ai/mcp/v1/sse"
	third, err := manager.Reconcile(context.Background(), changed)
	require.NoError(t, err)
	require.Equal(t, selfmanager.Result{Updated: 1, Deleted: 1}, third)

	serverAfter, err := store.GetMCPServerByName("pole-control-plane", "default")
	require.NoError(t, err)
	require.Equal(t, serverBefore.Id, serverAfter.Id)
	require.Equal(t, changed.MCP.Server.BackendAddress, serverAfter.BackendAddress)
	require.NotEqual(t, serverBefore.Revision, serverAfter.Revision)
	toolsAfter, err := store.GetMCPServerToolsByServerID(serverAfter.Id)
	require.NoError(t, err)
	require.Len(t, toolsAfter, 2)
	afterByName := map[string]*specai.MCPServerTool{}
	for _, tool := range toolsAfter {
		afterByName[tool.Name] = tool
	}
	require.Equal(t, toolIDs["list_namespaces"], afterByName["list_namespaces"].Id)
	require.Equal(t, "新的描述", afterByName["list_namespaces"].Description)
	require.NotEmpty(t, afterByName["list_mcp_servers"].Id)
	require.NotContains(t, afterByName, "stale_tool")

	require.Len(t, audit.events, 1)
	require.Equal(t, selfmanager.ActionUpdate, audit.events[0].Action)
	require.Equal(t, serverBefore.Revision, audit.events[0].BeforeRevision)
	require.Equal(t, serverAfter.Revision, audit.events[0].AfterRevision)
}

func TestManagerReconcileRevivesSoftDeletedMCPAggregate(t *testing.T) {
	t.Parallel()

	store := newMemoryStore()
	audit := &memoryAuditSink{}
	manager := selfmanager.NewManager(store, audit)
	desired := selfmanager.DesiredState{
		Trigger: "startup",
		MCP: &selfmanager.DesiredMCP{
			Server: &specai.MCPServer{
				Name:           "pole-control-plane",
				Namespace:      "default",
				Protocol:       "sse",
				BackendType:    "address",
				BackendAddress: "http://pole-server:8090/ai/mcp/v1/sse",
			},
			Tools: []*specai.MCPServerTool{{
				Name:        "list_namespaces",
				InputSchema: `{"type":"object"}`,
			}},
		},
	}
	_, err := manager.Reconcile(context.Background(), desired)
	require.NoError(t, err)
	deleted, err := store.GetMCPServerByName("pole-control-plane", "default")
	require.NoError(t, err)
	deleted.Flag = 1
	store.mcpServers[resourceKey(deleted.Namespace, deleted.Name)] = deleted
	audit.events = nil

	result, err := manager.Reconcile(context.Background(), desired)
	require.NoError(t, err)
	require.Equal(t, selfmanager.Result{Updated: 1}, result)

	revived, err := store.GetMCPServer(deleted.Id)
	require.NoError(t, err)
	require.Equal(t, deleted.Id, revived.Id)
	require.Zero(t, revived.Flag)
	require.Len(t, audit.events, 1)
	require.Equal(t, selfmanager.ActionUpdate, audit.events[0].Action)
}

func TestManagerReconcileConvergesLegacyMCPRootOnFirstRevive(t *testing.T) {
	store := newMemoryStore()
	store.preserveMCPRootIDOnCreate = true
	store.mcpServers["pole-system/pole-control-plane"] = &specai.MCPServer{
		Id: "legacy-root-id", Name: "pole-control-plane", Namespace: "pole-system",
		Protocol: "legacy", BackendType: "address", BackendAddress: "http://legacy.invalid",
		Revision: "legacy-revision", Flag: 1,
	}
	manager := selfmanager.NewManager(store, nil)
	result, err := manager.Reconcile(context.Background(), selfmanager.DesiredState{
		MCP: &selfmanager.DesiredMCP{
			Server: &specai.MCPServer{
				Name: "pole-control-plane", Namespace: "pole-system",
				Protocol: "sse", BackendType: "address",
				BackendAddress: "http://pole-server:8090/ai/mcp/v1/sse",
			},
			Tools: []*specai.MCPServerTool{{Name: "list_namespaces", InputSchema: `{}`}},
		},
	})
	require.NoError(t, err)
	require.Equal(t, selfmanager.Result{Created: 1}, result)
	actual, err := store.GetMCPServerByName("pole-control-plane", "pole-system")
	require.NoError(t, err)
	require.Equal(t, "legacy-root-id", actual.Id)
	require.Equal(t, "sse", actual.Protocol)
	require.Equal(t, "http://pole-server:8090/ai/mcp/v1/sse", actual.BackendAddress)
	require.NotEqual(t, "legacy-revision", actual.Revision)
	tools, err := store.GetMCPServerToolsByServerID("legacy-root-id")
	require.NoError(t, err)
	require.Len(t, tools, 1)
	require.Equal(t, "legacy-root-id", tools[0].McpServerId)
}

func TestManagerReconcileFailsClosedUntilCanonicalMCPRootIsObservable(t *testing.T) {
	store := newMemoryStore()
	store.hideMCPByName = true
	manager := selfmanager.NewManager(store, nil)
	result, err := manager.Reconcile(context.Background(), selfmanager.DesiredState{
		MCP: &selfmanager.DesiredMCP{
			Server: &specai.MCPServer{
				Name: "pole-control-plane", Namespace: "pole-system",
				Protocol: "sse", BackendType: "address",
				BackendAddress: "http://pole-server:8090/ai/mcp/v1/sse",
			},
			Tools: []*specai.MCPServerTool{{Name: "list_namespaces", InputSchema: `{}`}},
		},
	})
	require.ErrorContains(t, err, "is not observable after create")
	require.Equal(t, selfmanager.Result{}, result)
	require.Empty(t, store.mcpTools)
}

type memoryStore struct {
	mcpServers                map[string]*specai.MCPServer
	mcpTools                  map[string]map[string]*specai.MCPServerTool
	hideMCPByName             bool
	preserveMCPRootIDOnCreate bool
}

func newMemoryStore() *memoryStore {
	return &memoryStore{
		mcpServers: map[string]*specai.MCPServer{},
		mcpTools:   map[string]map[string]*specai.MCPServerTool{},
	}
}

func (s *memoryStore) CreateMCPServer(server *specai.MCPServer) error {
	if existing := s.mcpServers[resourceKey(server.Namespace, server.Name)]; s.preserveMCPRootIDOnCreate && existing != nil {
		existing.Flag = 0
		return nil
	}
	s.mcpServers[resourceKey(server.Namespace, server.Name)] = cloneMCPServer(server)
	return nil
}

func (s *memoryStore) UpdateMCPServer(server *specai.MCPServer) error {
	s.mcpServers[resourceKey(server.Namespace, server.Name)] = cloneMCPServer(server)
	return nil
}

func (s *memoryStore) GetMCPServerByName(name, namespace string) (*specai.MCPServer, error) {
	if s.hideMCPByName {
		return nil, nil
	}
	server := s.mcpServers[resourceKey(namespace, name)]
	if server != nil && server.Flag == 1 {
		return nil, nil
	}
	return cloneMCPServer(server), nil
}

func (s *memoryStore) GetMCPServer(id string) (*specai.MCPServer, error) {
	for _, server := range s.mcpServers {
		if server.Id == id {
			return cloneMCPServer(server), nil
		}
	}
	return nil, nil
}

func (s *memoryStore) CreateMCPServerTool(tool *specai.MCPServerTool) error {
	if s.mcpTools[tool.McpServerId] == nil {
		s.mcpTools[tool.McpServerId] = map[string]*specai.MCPServerTool{}
	}
	s.mcpTools[tool.McpServerId][tool.Name] = cloneMCPTool(tool)
	return nil
}

func (s *memoryStore) UpdateMCPServerTool(tool *specai.MCPServerTool) error {
	return s.CreateMCPServerTool(tool)
}

func (s *memoryStore) DeleteMCPServerTool(id string) error {
	for _, tools := range s.mcpTools {
		for name, tool := range tools {
			if tool.Id == id {
				delete(tools, name)
			}
		}
	}
	return nil
}

func (s *memoryStore) GetMCPServerToolsByServerID(serverID string) ([]*specai.MCPServerTool, error) {
	tools := make([]*specai.MCPServerTool, 0, len(s.mcpTools[serverID]))
	for _, tool := range s.mcpTools[serverID] {
		tools = append(tools, cloneMCPTool(tool))
	}
	return tools, nil
}

type memoryAuditSink struct {
	events []selfmanager.AuditEvent
}

func (s *memoryAuditSink) Record(_ context.Context, event selfmanager.AuditEvent) error {
	s.events = append(s.events, event)
	return nil
}

func resourceKey(namespace, name string) string {
	return namespace + "/" + name
}

func cloneMCPServer(value *specai.MCPServer) *specai.MCPServer {
	if value == nil {
		return nil
	}
	return proto.Clone(value).(*specai.MCPServer)
}

func cloneMCPTool(value *specai.MCPServerTool) *specai.MCPServerTool {
	if value == nil {
		return nil
	}
	return proto.Clone(value).(*specai.MCPServerTool)
}
