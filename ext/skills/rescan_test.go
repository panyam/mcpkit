package skills_test

import (
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/panyam/mcpkit/client"
	"github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/ext/skills"
	"github.com/panyam/mcpkit/server"
)

// writeSkill writes dir/name/SKILL.md, plus each extra file under the skill.
func writeSkill(t *testing.T, dir, name, description string, extra ...string) {
	t.Helper()
	sd := filepath.Join(dir, name)
	if err := os.MkdirAll(sd, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: " + name + "\ndescription: " + description + "\n---\nbody\n"
	if err := os.WriteFile(filepath.Join(sd, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, f := range extra {
		p := filepath.Join(sd, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// bootRescan serves a Provider over dir and connects a client that counts
// notifications/resources/list_changed.
func bootRescan(t *testing.T, dir string, opts ...skills.ProviderOption) (*skills.Provider, *skills.Client, *client.Client, func() int) {
	t.Helper()
	srv := server.NewServer(core.ServerInfo{Name: "skills-rescan", Version: "0.0.1"})
	p, err := skills.NewProvider(append([]skills.ProviderOption{skills.WithDirectory(dir)}, opts...)...)
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	p.RegisterWith(srv)
	t.Cleanup(func() { p.Close() })
	ts := httptest.NewServer(srv.Handler(server.WithStreamableHTTP(true)))
	t.Cleanup(ts.Close)

	var mu sync.Mutex
	n := 0
	c := client.NewClient(ts.URL+"/mcp", core.ClientInfo{Name: "skills-rescan", Version: "0.0.1"},
		client.WithGetSSEStream(),
		client.WithNotificationCallback(func(method string, _ any) {
			if method == "notifications/resources/list_changed" {
				mu.Lock()
				n++
				mu.Unlock()
			}
		}),
	)
	if err := c.Connect(t.Context()); err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	time.Sleep(100 * time.Millisecond) // let the GET SSE stream attach
	return p, skills.NewClient(c), c, func() int {
		mu.Lock()
		defer mu.Unlock()
		return n
	}
}

func resourceURIs(t *testing.T, c *client.Client) []string {
	t.Helper()
	defs, err := c.ListResources(t.Context())
	if err != nil {
		t.Fatalf("resources/list: %v", err)
	}
	var out []string
	for _, d := range defs {
		out = append(out, d.URI)
	}
	slices.Sort(out)
	return out
}

func skillDescriptions(t *testing.T, sc *skills.Client) map[string]any {
	t.Helper()
	entries, err := sc.ListSkillEntries(t.Context())
	if err != nil {
		t.Fatalf("skills/list: %v", err)
	}
	out := map[string]any{}
	for _, e := range entries {
		out[e.URI] = e.Frontmatter["description"]
	}
	return out
}

func TestRefresh_PicksUpAddedSkill(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "a", "A")
	p, sc, c, _ := bootRescan(t, dir)

	writeSkill(t, dir, "deploy", "D", "scripts/run.sh")
	if err := p.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	want := []string{"skill://a/SKILL.md", "skill://deploy/SKILL.md", "skill://deploy/scripts/run.sh"}
	if got := resourceURIs(t, c); !slices.Equal(got, want) {
		t.Errorf("resources/list = %v, want %v", got, want)
	}
	if got := skillDescriptions(t, sc); got["skill://deploy/SKILL.md"] != "D" {
		t.Errorf("skills/list = %v, want deploy listed", got)
	}
	if res, err := c.ReadResourceFull(t.Context(), "skill://deploy/scripts/run.sh"); err != nil || len(res.Contents) != 1 {
		t.Errorf("read run.sh = %+v, %v; want one content", res, err)
	}
}

func TestRefresh_DropsRemovedSkill(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "a", "A")
	writeSkill(t, dir, "deploy", "D")
	p, sc, c, _ := bootRescan(t, dir)

	if err := os.RemoveAll(filepath.Join(dir, "deploy")); err != nil {
		t.Fatal(err)
	}
	if err := p.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	if got := resourceURIs(t, c); !slices.Equal(got, []string{"skill://a/SKILL.md"}) {
		t.Errorf("resources/list = %v, want only a", got)
	}
	if got := skillDescriptions(t, sc); len(got) != 1 {
		t.Errorf("skills/list = %v, want only a", got)
	}
	if _, err := c.ReadResource(t.Context(), "skill://deploy/SKILL.md"); err == nil {
		t.Error("reading the removed skill succeeded, want an error")
	}
}

func TestRefresh_PicksUpChangedFrontmatter(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "a", "before")
	p, sc, c, _ := bootRescan(t, dir)

	writeSkill(t, dir, "a", "after")
	if err := p.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	if got := skillDescriptions(t, sc)["skill://a/SKILL.md"]; got != "after" {
		t.Errorf("skills/list description = %v, want after", got)
	}
	defs, err := c.ListResources(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) != 1 || defs[0].Description != "after" {
		t.Errorf("resources/list = %+v, want description after", defs)
	}
}

func TestRefresh_BadSkillKeepsPreviousCatalog(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "a", "A")
	p, _, c, _ := bootRescan(t, dir)
	before := p.Version()

	writeSkill(t, dir, "deploy", "D")
	bad := "---\nname: deploy-x\ndescription: D\n---\n"
	if err := os.WriteFile(filepath.Join(dir, "deploy", "SKILL.md"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	err := p.Refresh()
	if !errors.Is(err, skills.ErrSkillNameMismatch) {
		t.Fatalf("Refresh err = %v, want ErrSkillNameMismatch", err)
	}
	if got := resourceURIs(t, c); !slices.Equal(got, []string{"skill://a/SKILL.md"}) {
		t.Errorf("resources/list = %v, want the previous catalog", got)
	}
	if p.Version() == before {
		t.Error("Version did not move; a failed rescan still announces the change")
	}
}

func TestRefresh_OneBroadcastPerRescan(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "a", "A", "one.txt", "two.txt")
	p, _, _, count := bootRescan(t, dir)

	writeSkill(t, dir, "deploy", "D", "x.txt", "y.txt")
	if err := os.RemoveAll(filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
	if err := p.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if got := count(); got != 1 {
		t.Errorf("list_changed sent %d times, want 1", got)
	}
}

func TestRefresh_ConcurrentWithReads(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "a", "A", "refs/r.md")
	p, sc, c, _ := bootRescan(t, dir)

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				_, _ = sc.ListSkillEntries(t.Context())
				_, _ = c.ListResources(t.Context())
				_ = p.Resources()
			}
		}()
	}
	for i := range 20 {
		if i%2 == 0 {
			writeSkill(t, dir, "deploy", "D")
		} else {
			_ = os.RemoveAll(filepath.Join(dir, "deploy"))
		}
		_ = p.Refresh()
	}
	close(stop)
	wg.Wait()
}

func TestNotifyChangedEvents_RescansOnCreatedManifest(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "a", "A")
	p, _, c, _ := bootRescan(t, dir)

	writeSkill(t, dir, "deploy", "D")
	if err := p.NotifyChangedEvents(skills.PathChange{Path: "deploy/SKILL.md", Action: skills.ChangeActionCreated}); err != nil {
		t.Fatalf("NotifyChangedEvents: %v", err)
	}
	want := []string{"skill://a/SKILL.md", "skill://deploy/SKILL.md"}
	if got := resourceURIs(t, c); !slices.Equal(got, want) {
		t.Errorf("resources/list = %v, want %v", got, want)
	}
}

// A plain modify of a supporting file needs no walk: reads go to the FS.
func TestNotifyChanged_ModifiedSupportingFileSkipsRescan(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "a", "A", "notes.txt")
	p, _, c, _ := bootRescan(t, dir)

	writeSkill(t, dir, "deploy", "D")
	if err := p.NotifyChanged("a/notes.txt"); err != nil {
		t.Fatalf("NotifyChanged: %v", err)
	}
	want := []string{"skill://a/SKILL.md", "skill://a/notes.txt"}
	if got := resourceURIs(t, c); !slices.Equal(got, want) {
		t.Errorf("resources/list = %v, want %v (no rescan)", got, want)
	}
}

func TestFSWatcher_AddedSkillBecomesListable(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "a", "A")
	cwc, _ := bootFSWatcherTest(t, dir)
	sc := skills.NewClient(cwc.Client)

	writeSkill(t, dir, "deploy", "D", "refs/r.md")
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, ok := skillDescriptions(t, sc)["skill://deploy/SKILL.md"]; ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("deploy never appeared in skills/list: %v", skillDescriptions(t, sc))
		}
		time.Sleep(50 * time.Millisecond)
	}
	want := []string{"skill://a/SKILL.md", "skill://deploy/SKILL.md", "skill://deploy/refs/r.md"}
	for time.Now().Before(deadline) && !slices.Equal(resourceURIs(t, cwc.Client), want) {
		time.Sleep(50 * time.Millisecond)
	}
	if got := resourceURIs(t, cwc.Client); !slices.Equal(got, want) {
		t.Errorf("resources/list = %v, want %v", got, want)
	}
}
