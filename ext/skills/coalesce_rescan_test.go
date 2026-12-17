package skills_test

import (
	"context"
	"errors"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/panyam/mcpkit/client"
	"github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/ext/skills"
	"github.com/panyam/mcpkit/server"
)

// walkCountFS counts opens of the FS root. buildCatalog opens the root a
// fixed number of times per walk, so the count grows in step with walks.
type walkCountFS struct {
	fs.FS
	roots atomic.Int64
}

func (w *walkCountFS) Open(name string) (fs.File, error) {
	if name == "." {
		w.roots.Add(1)
	}
	return w.FS.Open(name)
}

// bootCounted is bootRescan over a walkCountFS. It also records the
// _meta version each list_changed broadcast reports.
func bootCounted(t *testing.T, dir string, opts ...skills.ProviderOption) (*skills.Provider, *walkCountFS, *client.Client, func() []uint64) {
	t.Helper()
	wfs := &walkCountFS{FS: os.DirFS(dir)}
	srv := server.NewServer(core.ServerInfo{Name: "skills-coalesce", Version: "0.0.1"})
	p, err := skills.NewProvider(append([]skills.ProviderOption{skills.WithFS(wfs)}, opts...)...)
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	p.RegisterWith(srv)
	t.Cleanup(func() { p.Close() })
	ts := httptest.NewServer(srv.Handler(server.WithStreamableHTTP(true)))
	t.Cleanup(ts.Close)

	var mu sync.Mutex
	var versions []uint64
	c := client.NewClient(ts.URL+"/mcp", core.ClientInfo{Name: "skills-coalesce", Version: "0.0.1"},
		client.WithGetSSEStream(),
		client.WithNotificationCallback(func(method string, params any) {
			if method != "notifications/resources/list_changed" {
				return
			}
			mu.Lock()
			versions = append(versions, broadcastVersion(params))
			mu.Unlock()
		}),
	)
	if err := c.Connect(t.Context()); err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	time.Sleep(100 * time.Millisecond) // let the GET SSE stream attach
	return p, wfs, c, func() []uint64 {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(versions)
	}
}

func broadcastVersion(params any) uint64 {
	m, _ := params.(map[string]any)
	meta, _ := m["_meta"].(map[string]any)
	pc, _ := meta[skills.MetaKeyPathsChanged].(map[string]any)
	v, _ := pc["version"].(float64)
	return uint64(v)
}

// walksPerRescan measures how many root opens one walk makes.
func walksPerRescan(t *testing.T, p *skills.Provider, wfs *walkCountFS) int64 {
	t.Helper()
	before := wfs.roots.Load()
	if err := p.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	return wfs.roots.Load() - before
}

// A git checkout across many skills sends one created event per file. With
// a coalesce window they cost one walk, not one each.
func TestNotifyChangedEvents_OneRescanPerCoalesceWindow(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "a", "A")
	p, wfs, c, _ := bootCounted(t, dir, skills.WithCoalesceWindow(100*time.Millisecond))
	per := walksPerRescan(t, p, wfs)
	if per == 0 {
		t.Fatal("walkCountFS saw no root opens; the counter is not measuring walks")
	}
	time.Sleep(300 * time.Millisecond) // let Refresh's own flush pass

	before := wfs.roots.Load()
	for i := range 50 {
		name := "s" + string(rune('a'+i/26)) + string(rune('a'+i%26))
		writeSkill(t, dir, name, "S")
		if err := p.NotifyChangedEvents(skills.PathChange{Path: name + "/SKILL.md", Action: skills.ChangeActionCreated}); err != nil {
			t.Fatalf("NotifyChangedEvents: %v", err)
		}
	}
	time.Sleep(400 * time.Millisecond)
	if got := wfs.roots.Load() - before; got != per {
		t.Errorf("50 events in one window walked the FS %d times, want 1", got/per)
	}
	if got := len(resourceURIs(t, c)); got != 51 {
		t.Errorf("resources/list has %d entries after the window, want 51", got)
	}
}

// The version moves on each event, so a polling client sees a change at
// once. The walk comes later, so the broadcast must report a version past
// every one a client could have cached over the old catalog.
func TestNotifyChangedEvents_DeferredRescanBumpsVersionAgain(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "a", "A")
	p, _, c, versions := bootCounted(t, dir, skills.WithCoalesceWindow(100*time.Millisecond))

	writeSkill(t, dir, "deploy", "D")
	if err := p.NotifyChangedEvents(skills.PathChange{Path: "deploy/SKILL.md", Action: skills.ChangeActionCreated}); err != nil {
		t.Fatalf("NotifyChangedEvents: %v", err)
	}
	early := p.Version()
	time.Sleep(400 * time.Millisecond)

	if p.Version() <= early {
		t.Errorf("Version = %d after the walk, want past %d, the version a poll saw before it", p.Version(), early)
	}
	got := versions()
	if len(got) != 1 || got[0] != p.Version() {
		t.Errorf("broadcast versions = %v, want [%d]", got, p.Version())
	}
	want := []string{"skill://a/SKILL.md", "skill://deploy/SKILL.md"}
	if uris := resourceURIs(t, c); !slices.Equal(uris, want) {
		t.Errorf("resources/list = %v, want %v", uris, want)
	}
}

// A walk inside the flush has no caller to return its error to. It goes
// to the watcher's error handler, and the previous catalog keeps serving.
func TestFSWatcher_DeferredRescanErrorReachesHandler(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "a", "A")
	errs := make(chan error, 64)
	_, p := bootFSWatcherTest(t, dir,
		skills.WithCoalesceWindow(100*time.Millisecond),
		skills.WithFSWatcher(skills.WithFSWatcherErrorHandler(func(err error) {
			select {
			case errs <- err:
			default:
			}
		})),
	)

	if err := os.MkdirAll(filepath.Join(dir, "deploy"), 0o755); err != nil {
		t.Fatal(err)
	}
	bad := "---\nname: deploy-x\ndescription: D\n---\n"
	if err := os.WriteFile(filepath.Join(dir, "deploy", "SKILL.md"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		select {
		case err := <-errs:
			if errors.Is(err, skills.ErrSkillNameMismatch) {
				if got := p.Resources(); len(got) != 1 || got[0].URI != "skill://a/SKILL.md" {
					t.Errorf("Resources = %v, want only the previous catalog", got)
				}
				return
			}
		case <-ctx.Done():
			t.Fatal("ErrSkillNameMismatch never reached the watcher's error handler")
		}
	}
}
