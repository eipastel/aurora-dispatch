package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/platform"
)

// testApp loads a configuration from a temp directory and wires it.
func testApp(t *testing.T, config string) (*app, error) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(serveOptions{configPath: path, stateDir: filepath.Join(dir, "state")})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	layout := platform.NewLayout(cfg.StateDir)
	if err := layout.Prepare(); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	return wire(cfg, path, layout, slog.New(slog.DiscardHandler))
}

func TestServerAnswersAndClosesItsStore(t *testing.T) {
	a, err := testApp(t, `{"store":"sqlite","runner":"fake"}`)
	if err != nil {
		t.Fatalf("wire: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serverSide, clientSide := mcp.NewInMemoryTransports()
	served := make(chan error, 1)
	go func() { served <- a.run(ctx, serverSide) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_tasks"})
	if err != nil || result.IsError {
		t.Fatalf("list_tasks = %+v, %v", result, err)
	}
	_ = session.Close()
	select {
	case <-served:
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
	if _, err := a.store.Tasks(context.Background(), ""); err == nil {
		t.Error("store should be closed")
	}
}

func TestUnusableDatabaseStopsStartup(t *testing.T) {
	cfg := platform.File{Store: "sqlite"}
	layout := platform.NewLayout(t.TempDir())
	// A directory where the database file belongs cannot be opened.
	if err := os.MkdirAll(layout.DatabaseFile(), 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := openStore(cfg, layout)
	if err == nil || store != nil || !strings.Contains(err.Error(), "open the task store") {
		t.Fatalf("openStore = %v, %v", store, err)
	}
}

func TestMemoryStoreNeedsNoDatabase(t *testing.T) {
	layout := platform.NewLayout(t.TempDir())
	store, err := openStore(platform.File{Store: "memory"}, layout)
	if err != nil || store == nil {
		t.Fatalf("openStore = %v, %v", store, err)
	}
	if _, err := os.Stat(layout.DatabaseFile()); !os.IsNotExist(err) {
		t.Errorf("database should not exist: %v", err)
	}
}

func TestMaintenanceStepsPruneTheHistory(t *testing.T) {
	a, err := testApp(t, `{"store":"memory","runner":"fake","history_retention_days":1}`)
	if err != nil {
		t.Fatalf("wire: %v", err)
	}
	t.Cleanup(func() { _ = a.engine.Shutdown(context.Background()) })
	record := core.HistoryRecord{TaskID: "t_old", UpdatedAt: time.Now().AddDate(0, 0, -5)}
	if err := historyRecorder(a.layout).Record(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	for _, step := range a.maintenanceSteps() {
		if err := step(context.Background()); err != nil {
			t.Fatalf("step: %v", err)
		}
	}
	data, err := os.ReadFile(filepath.Join(a.layout.HistoryDir(), "index.jsonl"))
	if err != nil || len(data) != 0 {
		t.Fatalf("index = %q, %v", data, err)
	}
}
