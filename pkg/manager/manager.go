package manager

import (
	"context"
	"errors"
	"log"
	"runtime"
	"sync"

	"github.com/mae-cli/mae-core/pkg/config"
	"github.com/mae-cli/mae-core/pkg/dispatch"
	"github.com/mae-cli/mae-core/pkg/engine"
	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/ollama"
	"github.com/mae-cli/mae-core/pkg/runner"
	"github.com/mae-cli/mae-core/pkg/store"
	"github.com/mae-cli/mae-core/pkg/task"
)

type Manager struct {
	cfg            node.NodeConfig
	nodes          dispatch.NodeSet // core: *localNode. Cluster build swaps in the ClusterState adapter.
	runner         runner.Runner
	ollamaClient   *ollama.Client
	srv            *engine.Engine // becomes *engine after the rename
	store          *store.Store
	registry       *task.TaskRegistry
	approvers      *task.ApproverRegistry
	opts           Options
	tools          *node.ToolSet
	port           uint16
	lastModelsHash string
	cachedModels   []*node.ModelInfo // static model list; refreshed on demand in refreshSnapshot
	remoteOpen     dispatch.RemoteOpener

	mcpMu       sync.Mutex
	mcpReloadMu sync.Mutex
	mcpServers  []config.MCPServerSpec

	ready     chan struct{}
	readyOnce sync.Once
}

var (
	ErrNotReady   = errors.New("manager not ready")
	ErrInvalidMCP = errors.New("invalid MCP config")
)

func New(
	port uint16,
	nodeCfg node.NodeConfig,
	store *store.Store,
	registry *task.TaskRegistry,
	approvers *task.ApproverRegistry,
	opts Options,
) *Manager {
	nodes := opts.Nodes
	if nodes == nil {
		nodes = dispatch.NewLocalNode(registry)
	}

	ollamaClient := ollama.NewClient()
	ollamaClient.SetNumCtx(nodeCfg.NumCtx)            // 0 keeps the built-in default
	ollamaClient.SetKeepAlive(nodeCfg.ModelKeepAlive) // "" keeps the server default

	return &Manager{
		port:         port,
		cfg:          nodeCfg,
		store:        store,
		registry:     registry,
		approvers:    approvers,
		nodes:        nodes,
		opts:         opts,
		ollamaClient: ollamaClient,
		mcpServers:   nodeCfg.MCPServers,
		ready:        make(chan struct{}),
		// Note: 'tools' is intentionally initialized in Start() with proper NodeID and mcpmanager.
	}
}

func (m *Manager) Port() uint16           { return m.port }
func (m *Manager) Ready() <-chan struct{} { return m.ready }

func (m *Manager) Start(ctx context.Context) error {
	// Crash recovery: rows left 'running' by a previous process are marked
	// failed / reset to pending so they don't linger forever.
	if m.store != nil {
		if err := m.store.InterruptRunningTasks(ctx); err != nil {
			log.Printf("store: interrupt running tasks: %v", err)
		}
		if err := m.store.ResetStuckPlans(ctx); err != nil {
			log.Printf("store: reset stuck plans: %v", err)
		}
	}

	m.tools = node.NewToolSet(node.ManagerNodeID, m.cfg)
	defer m.tools.Close()
	if res := m.tools.Reload(ctx, m.MCPServers()); len(res.Failed) > 0 {
		log.Printf("mcp: failed to start: %v", res.Failed)
	}
	localRunner := runner.NewLocalRunner(node.ManagerNodeID, m.cfg, m.ollamaClient, m.approvers, m.tools)

	srv := engine.NewEngine(localRunner, m.cfg, m.approvers, m.nodes, m.store, m.registry)
	srv.Remote = m.opts.RemoteOpen // nil in core
	m.srv = srv

	// Self-register with the real model list.
	manifest := m.staticManifest(ctx)
	m.cachedModels = manifest.AvailableModels
	m.lastModelsHash = manifest.ModelsHash
	m.nodes.SetSelf(manifest)

	snap := m.tools.Snapshot()
	log.Printf("manager registered itself as %s with %d models, %d mcp tools, %d tools advertised, mcp servers configured=%d connected=%v",
		node.ManagerNodeID, len(manifest.AvailableModels), len(snap.Tools), len(manifest.ToolNames),
		len(m.MCPServers()), m.tools.Connected())

	m.readyOnce.Do(func() { close(m.ready) })

	if dir, err := config.GetMaeDir(); err == nil {
		if err := node.WatchMCPConfig(ctx, dir, func() { m.reloadMCPFromFile(ctx) }); err != nil {
			log.Printf("mcp: config watcher disabled: %v", err)
		}
	}

	// No periodic telemetry polling: system diagnostics are queried on
	// demand at placement (model-selection) time, via the local node's
	// refresher. The initial manifest above still registers the node.
	if ln, ok := m.nodes.(interface{ SetRefresher(func() *node.Snapshot) }); ok {
		ln.SetRefresher(func() *node.Snapshot { return m.refreshSnapshot(ctx) })
	}
	if m.opts.Serve == nil {
		log.Printf("manager running in-process (no gRPC listener)")
		<-ctx.Done()
		log.Println("manager shutting down...")
		return nil
	}

	return m.opts.Serve(ctx, m)
}

func (m *Manager) Title(ctx context.Context, prompt string) (string, error) {
	if m.srv == nil {
		return "", task.ErrNotStarted
	}
	return m.srv.Title(ctx, prompt)
}

// refreshSnapshot probes telemetry on demand (called at placement time via
// localNode's refresher) and updates the model cache when the installed
// model list changed.
func (m *Manager) refreshSnapshot(ctx context.Context) *node.Snapshot {
	snap := m.dynamicTelemetry(ctx)
	if snap.ModelsHash != m.lastModelsHash {
		node.CollectStaticManifest(ctx, snap, m.ollamaClient)
		if snap.AvailableModels != nil {
			m.cachedModels = snap.AvailableModels
			m.lastModelsHash = snap.ModelsHash
		}
	}
	snap.AvailableModels = m.cachedModels
	ts := m.tools.Snapshot()
	snap.Tools, snap.ToolNames, snap.ToolsHash = ts.Infos, ts.Names, ts.Hash
	return snap
}

// Compiles identity baselines for the manager without scanning local models
func (m *Manager) staticManifest(ctx context.Context) *node.Snapshot {
	info := m.minimalInfo()
	node.CollectDynamicTelemetry(ctx, info, m.ollamaClient)
	node.CollectStaticManifest(ctx, info, m.ollamaClient)

	snap := m.tools.Snapshot()
	info.Tools, info.ToolNames, info.ToolsHash = snap.Infos, snap.Names, snap.Hash
	return info
}

// Pulls telemetry data for the manager
func (m *Manager) dynamicTelemetry(ctx context.Context) *node.Snapshot {
	info := m.minimalInfo()
	node.CollectDynamicTelemetry(ctx, info, m.ollamaClient)
	return info
}

func (m *Manager) minimalInfo() *node.Snapshot {
	return &node.Snapshot{
		CpuCores: int32(runtime.NumCPU()),
	}
}
