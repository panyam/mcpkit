package skills

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/server"
)

// Provider walks an io/fs.FS, identifies SEP-2640 skills by SKILL.md
// presence, and exposes each skill's files as MCP resources under the
// skill:// URI convention.
//
// NewProvider walks the FS once and surfaces any structural violation
// (name mismatch, invalid skill name) as a typed error before any resource
// is registered with a server.
type Provider struct {
	cfg providerConfig
	cat atomic.Pointer[catalog]

	// rescanMu orders catalog swaps against each other and against
	// RegisterWith, so the server's resources always match the catalog
	// last published.
	rescanMu sync.Mutex

	versionMu sync.RWMutex
	version   uint64
	srv       *server.Server
	indexer   *Indexer

	notifyMu      sync.Mutex
	pendingPaths  map[string]PathChangeEntry
	rescanPending bool
	flushTimer    *time.Timer
	lastBroadcast time.Time
	closed        bool
	draining      bool

	watcher *fsWatcher
}

// catalog is one walk's result: the skills found and the resources they
// serve. A Provider reads it through an atomic pointer and never mutates a
// published catalog, so a reader sees one walk's view from start to end.
type catalog struct {
	skills    []*skillEntry
	resources []*resourceEntry // sorted by URI
	byURI     map[string]*resourceEntry
}

type skillEntry struct {
	dirPath string      // path within cfg.fsys, e.g. "git-workflow" or "acme/billing/refunds"
	uriSegs []string    // full skill-path segments including uriPrefix
	fm      Frontmatter // parsed SKILL.md frontmatter
	body    []byte      // SKILL.md body bytes
}

type resourceEntry struct {
	URI        string
	skill      *skillEntry
	fsPath     string // path within cfg.fsys; for archive resources this is the skill dir
	mimeType   string
	isManifest bool
	isArchive  bool
}

// NewProvider walks the configured fs.FS and returns a Provider with
// every skill's files mapped to MCP resources under the skill:// URI
// scheme. Refresh, and NotifyChangedEvents for a created, deleted or
// SKILL.md path, walk the FS again and swap in the new set.
//
// Errors at construction:
//   - ErrProviderMissingFS when neither WithFS nor WithDirectory was
//     supplied.
//   - Frontmatter parse errors (ErrMissingFrontmatter, etc.) on a
//     malformed SKILL.md.
//   - ErrSkillNameMismatch when frontmatter name does not equal the
//     skill's parent directory base name.
//   - ErrInvalidSkillName when the final skill-path segment violates the
//     Agent Skills naming rules (the directory name and the matching
//     frontmatter name must both satisfy them).
func NewProvider(opts ...ProviderOption) (*Provider, error) {
	cfg := providerConfig{metaPrefix: MetaPrefix, directoryReadCacheScope: CacheScopePublic}
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.fsys == nil {
		return nil, ErrProviderMissingFS
	}
	if cfg.root == "" {
		cfg.root = "."
	}

	p := &Provider{cfg: cfg}
	cat, err := buildCatalog(&p.cfg)
	if err != nil {
		return nil, err
	}
	p.cat.Store(cat)
	if cfg.fsWatcherEnabled {
		if cfg.hostRoot == "" {
			return nil, ErrFSWatcherMissingHostRoot
		}
		w, err := newFSWatcher(cfg.hostRoot, cfg.fsWatcherIgnore, !cfg.includeHidden, cfg.fsWatcherErrHandler)
		if err != nil {
			return nil, err
		}
		p.watcher = w
	}
	return p, nil
}

// catalog returns the catalog from the most recent successful walk.
func (p *Provider) catalog() *catalog {
	return p.cat.Load()
}

// rescan walks the FS again. On success it publishes the new catalog and,
// once RegisterWith has bound a server, swaps the server's skill resources
// to match in one batch. SwapResources sends no notification, so the
// caller's own list_changed broadcast is the only one. On error the
// previous catalog stays in place.
func (p *Provider) rescan() error {
	p.rescanMu.Lock()
	defer p.rescanMu.Unlock()
	next, err := buildCatalog(&p.cfg)
	if err != nil {
		return err
	}
	prev := p.cat.Swap(next)

	p.versionMu.RLock()
	srv := p.srv
	p.versionMu.RUnlock()
	if srv == nil {
		return nil
	}
	add := make([]server.Resource, 0, len(next.resources))
	for _, r := range next.resources {
		add = append(add, server.Resource{ResourceDef: p.defFor(r), Handler: p.makeHandler(r)})
	}
	var remove []string
	for _, r := range prev.resources {
		if _, kept := next.byURI[r.URI]; !kept {
			remove = append(remove, r.URI)
		}
	}
	srv.Registry().SwapResources(add, remove)
	return nil
}

// buildCatalog walks cfg.fsys: it finds every SKILL.md, then per skill
// parses the manifest and registers every file in its subtree as a
// resource. Resources come back sorted by URI.
func buildCatalog(cfg *providerConfig) (*catalog, error) {
	c := &catalog{byURI: map[string]*resourceEntry{}}
	var skillDirs []string
	walkErr := fs.WalkDir(cfg.fsys, cfg.root, func(walkPath string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if skip, err := cfg.skipHidden(walkPath, cfg.root, d); skip {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if path.Base(walkPath) != ManifestFilename {
			return nil
		}
		dir := path.Dir(walkPath)
		if dir == "." {
			return fmt.Errorf("%w: SKILL.md at FS root", ErrManifestNotInRoot)
		}
		skillDirs = append(skillDirs, dir)
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("skills: walk: %w", walkErr)
	}

	sort.Strings(skillDirs)

	// Nesting is permitted as of the 2026-08-21 SEP-2640 revision, which
	// reversed the June rule forbidding a SKILL.md in a descendant directory.
	// Publication is flat: each skill below gets its own entry whose URI
	// merely shares a path prefix with its parent's.
	owned := make(map[string]bool, len(skillDirs))
	for _, dir := range skillDirs {
		owned[dir] = true
	}

	for _, dir := range skillDirs {
		if err := c.registerSkill(cfg, dir, owned); err != nil {
			return nil, err
		}
	}
	sort.Slice(c.resources, func(i, j int) bool {
		return c.resources[i].URI < c.resources[j].URI
	})
	return c, nil
}

// registerSkill catalogs one skill and registers a resource for each file it
// owns.
//
// owned is the set of every skill directory on the FS. A file inside a nested
// skill is registered once, by that nested skill, not again by each ancestor:
// one file is one resource at one URI, so registering it twice would be a
// duplicate-URI error rather than a second copy.
//
// This is only about who serves the bytes. The enclosing skill still lists
// those files in its own resources manifest, because SEP-2640 makes a
// manifest complete over the whole subtree — see Indexer.buildResources. A
// file therefore appears in two manifests and at one URI, which is exactly
// what the SEP's completeness rule describes.
func (c *catalog) registerSkill(cfg *providerConfig, dirPath string, owned map[string]bool) error {
	skillFilePath := path.Join(dirPath, ManifestFilename)
	src, err := fs.ReadFile(cfg.fsys, skillFilePath)
	if err != nil {
		return fmt.Errorf("skills: read %s: %w", skillFilePath, err)
	}
	fm, body, err := ParseFrontmatter(src)
	if err != nil {
		return fmt.Errorf("skills: %s: %w", skillFilePath, err)
	}

	dirName := path.Base(dirPath)
	if fm.Name != dirName {
		return fmt.Errorf("%w: directory %q vs frontmatter name %q", ErrSkillNameMismatch, dirName, fm.Name)
	}
	if err := ValidateSkillName(dirName); err != nil {
		return fmt.Errorf("skills: %s: %w", skillFilePath, err)
	}

	uriSegs := make([]string, 0, len(cfg.uriPrefix)+strings.Count(dirPath, "/")+1)
	uriSegs = append(uriSegs, cfg.uriPrefix...)
	uriSegs = append(uriSegs, strings.Split(dirPath, "/")...)

	skill := &skillEntry{
		dirPath: dirPath,
		uriSegs: uriSegs,
		fm:      fm,
		body:    body,
	}
	c.skills = append(c.skills, skill)

	if cfg.archiveMode != ArchiveFormatUnknown {
		return c.registerArchive(skill, cfg.archiveMode)
	}

	return fs.WalkDir(cfg.fsys, dirPath, func(walkPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if skip, err := cfg.skipHidden(walkPath, dirPath, d); skip {
			return err
		}
		if d.IsDir() {
			return nil
		}
		// Skip anything a nested skill owns; it registers those itself.
		if d := path.Dir(walkPath); d != dirPath && owned[d] {
			return nil
		}
		for d := path.Dir(walkPath); d != dirPath && d != "." && d != "/"; d = path.Dir(d) {
			if owned[d] {
				return nil
			}
		}
		rel := strings.TrimPrefix(walkPath, dirPath)
		rel = strings.TrimPrefix(rel, "/")
		if rel == "" {
			return nil
		}
		fileSegs := strings.Split(rel, "/")
		return c.registerResource(skill, fileSegs, walkPath)
	})
}

func (c *catalog) registerArchive(skill *skillEntry, mode ArchiveFormat) error {
	uri := Scheme + "://" + joinSegments(skill.uriSegs) + mode.Suffix()
	if _, exists := c.byURI[uri]; exists {
		return fmt.Errorf("skills: duplicate archive URI %q", uri)
	}
	entry := &resourceEntry{
		URI:       uri,
		skill:     skill,
		fsPath:    skill.dirPath,
		mimeType:  mode.MimeType(),
		isArchive: true,
	}
	c.resources = append(c.resources, entry)
	c.byURI[uri] = entry
	return nil
}

func (c *catalog) registerResource(skill *skillEntry, fileSegs []string, fsPath string) error {
	all := make([]string, 0, len(skill.uriSegs)+len(fileSegs))
	all = append(all, skill.uriSegs...)
	all = append(all, fileSegs...)
	uri := Scheme + "://" + strings.Join(all, "/")
	if _, exists := c.byURI[uri]; exists {
		return fmt.Errorf("skills: duplicate resource URI %q", uri)
	}
	entry := &resourceEntry{
		URI:        uri,
		skill:      skill,
		fsPath:     fsPath,
		mimeType:   detectMimeType(fileSegs),
		isManifest: len(fileSegs) == 1 && fileSegs[0] == ManifestFilename,
	}
	c.resources = append(c.resources, entry)
	c.byURI[uri] = entry
	return nil
}

// Resources returns the cataloged resource definitions in stable
// URI-sorted order, suitable for inspection or for callers that need a
// list view without going through a server registration.
func (p *Provider) Resources() []core.ResourceDef {
	cat := p.catalog()
	out := make([]core.ResourceDef, 0, len(cat.resources))
	for _, r := range cat.resources {
		out = append(out, p.defFor(r))
	}
	return out
}

// RegisterWith installs each cataloged resource onto srv via the
// existing RegisterResource path. The handler streams the file from
// the underlying fs.FS at request time. Resources are registered in
// stable URI-sorted order.
//
// RegisterWith also declares the io.modelcontextprotocol/skills
// extension on srv via srv.RegisterExtension so the capability appears
// in the initialize response. RegisterExtension is keyed by extension
// ID and idempotent, so an explicit srv.RegisterExtension or
// server.WithExtension call on the same SkillsExtension causes no
// double-emit.
//
// Unless WithoutDirectoryRead was supplied to NewProvider, RegisterWith
// also installs the SEP-2640 resources/directory/read handler (added by
// SEP commit 2e04c48d) and emits {"directoryRead": true} inside the
// extension's capability settings. The Provider walks its underlying
// fs.FS at request time to enumerate the requested directory's direct
// children.
//
// RegisterWith also constructs an internal Indexer and registers the
// skills/list and skills/get methods on srv. Both are registered
// unconditionally, because declaring the extension commits a server to
// serving both; a server with nothing to enumerate answers skills/list with
// an empty array. Use WithIndexCacheTTL to tune the Indexer's cache
// freshness.
func (p *Provider) RegisterWith(srv *server.Server) {
	p.rescanMu.Lock()
	p.versionMu.Lock()
	p.srv = srv
	p.versionMu.Unlock()
	for _, r := range p.catalog().resources {
		srv.RegisterResource(p.defFor(r), p.makeHandler(r))
	}
	p.rescanMu.Unlock()
	srv.RegisterExtension(SkillsExtension{DirectoryRead: !p.cfg.suppressDirectoryRead})
	if !p.cfg.suppressDirectoryRead {
		srv.HandleMethod(MethodResourcesDirectoryRead, p.handleDirectoryRead)
	}
	var opts []IndexerOption
	if p.cfg.indexCacheTTL > 0 {
		opts = append(opts, WithIndexerCacheTTL(p.cfg.indexCacheTTL))
	}
	idx := NewIndexer(p, opts...)
	p.versionMu.Lock()
	p.indexer = idx
	p.versionMu.Unlock()
	idx.RegisterWith(srv)
	srv.UseMiddleware(skillURIValidationMiddleware)

	if p.watcher != nil {
		p.watcher.start(p)
	}
}

// Version returns the Provider's monotonic invalidation counter. The
// counter starts at zero and increments on every NotifyChanged /
// Refresh call. Consumers use Version() to drive cache freshness — the
// Indexer compares the counter at cache-build time against the current
// value and rebuilds on mismatch.
//
// Forward-compatible with the per-artifact counters proposed in #798:
// when those land, the global counter remains as the ceiling that any
// per-artifact counter increments alongside.
func (p *Provider) Version() uint64 {
	p.versionMu.RLock()
	defer p.versionMu.RUnlock()
	return p.version
}

// NotifyChanged is the simple Applier entry point: every path in the
// argument list is treated as ChangeActionModified with the call-time
// timestamp. Sugar over NotifyChangedEvents for Detectors that only
// know "this path is dirty"; Detectors with richer signals (fsnotify
// distinguishing CREATE / WRITE / REMOVE, webhooks carrying mtime)
// should call NotifyChangedEvents directly.
//
// See NotifyChangedEvents for coalesce / throttle / dedup semantics
// and dual-wire delivery behavior.
func (p *Provider) NotifyChanged(paths ...string) error {
	events := make([]PathChange, len(paths))
	for i, ph := range paths {
		events[i] = PathChange{Path: ph}
	}
	return p.NotifyChangedEvents(events...)
}

// NotifyChangedEvents is the typed Applier entry point. The Provider
// bumps its version counter, invalidates the Indexer cache so the
// next skills/list or skills/get rebuilds, accumulates the events into a
// deduplicated pending set, and — subject to the coalesce window and
// throttle interval — broadcasts a notifications/resources/list_changed
// event to subscribed sessions on the stateful wire.
//
// # Dedup semantics
//
// Pending paths are keyed by Path; multiple events for the same path
// within a coalesce window collapse to one entry under latest-wins
// rules (action, timestamp, and digest from the most recent event
// supersede earlier ones). Five NotifyChangedEvents calls naming the
// same path produce one entry in the broadcast payload.
//
// # Flow control
//
// WithCoalesceWindow(d): when set, NotifyChangedEvents schedules a
// trailing-edge flush at now+d (resetting the timer on each call).
// When d is zero, every call flushes immediately.
//
// WithMinBroadcastInterval(d): when set, a flush arriving within d of
// the last broadcast defers to last+d so subscribers never see two
// broadcasts closer than d apart.
//
// The version counter bump and Indexer cache invalidation happen
// immediately on every call regardless of coalesce/throttle — only
// the broadcast is deferred. Polling stateless clients see the bumped
// _meta version on their next skills/list call without waiting for the
// coalesce window.
//
// # Dual-wire
//
// Broadcast targets the stateful/streamable-HTTP wire. Stateless
// clients (SEP-2575) have no persistent push channel; they detect
// changes by polling skills/list and comparing the MetaKeyVersion
// value in the result's _meta.
//
// # Rescan
//
// An event with ChangeActionCreated or ChangeActionDeleted, or one whose
// path ends in SKILL.md, can change the set of skills or their
// frontmatter, so the FS gets walked again, as Refresh does. A plain
// modify of any other file skips the walk, because reads already go to
// the FS. A failed walk keeps the previous catalog, and the broadcast
// still goes out.
//
// With a coalesce window and a bound server, the walk waits for the
// flush, so a burst of events costs one walk. The flush bumps the version
// again after the walk, and the broadcast reports that version, so no
// client keeps the old catalog under the final version. A failed walk in
// the flush goes to WithFSWatcherErrorHandler, if one is set, and to
// slog. Otherwise the walk runs before NotifyChangedEvents returns, and
// its error is returned.
//
// # Lifecycle
//
// Safe to call before RegisterWith (the broadcast is a no-op until a
// server is bound) and from any goroutine. After Close(), version and
// Indexer cache invalidation still fire but broadcasts are suppressed.
func (p *Provider) NotifyChangedEvents(events ...PathChange) error {
	var rerr error
	if needsRescan(events) && !p.deferRescan() {
		rerr = p.rescan()
	}
	return errors.Join(rerr, p.notifyChanged(events))
}

// deferRescan marks a walk for the next flush and reports true, when a
// flush is sure to come: a coalesce window is set and a server is bound.
func (p *Provider) deferRescan() bool {
	if p.cfg.coalesceWindow <= 0 {
		return false
	}
	p.versionMu.RLock()
	bound := p.srv != nil
	p.versionMu.RUnlock()
	if !bound {
		return false
	}
	p.notifyMu.Lock()
	defer p.notifyMu.Unlock()
	if p.closed || p.draining {
		return false
	}
	p.rescanPending = true
	return true
}

// needsRescan reports whether events can change which skills exist or
// what their frontmatter says.
func needsRescan(events []PathChange) bool {
	for _, ev := range events {
		switch {
		case ev.Path == "":
		case ev.Action == ChangeActionCreated, ev.Action == ChangeActionDeleted:
			return true
		case path.Base(ev.Path) == ManifestFilename:
			return true
		}
	}
	return false
}

// notifyChanged bumps the version, invalidates the Indexer and schedules
// the broadcast; NotifyChangedEvents documents the semantics.
func (p *Provider) notifyChanged(events []PathChange) error {
	now := time.Now()

	p.versionMu.Lock()
	p.version++
	srv := p.srv
	idx := p.indexer
	p.versionMu.Unlock()

	p.notifyMu.Lock()
	if p.closed || p.draining {
		p.notifyMu.Unlock()
		if idx != nil {
			idx.Invalidate()
		}
		return nil
	}
	if p.pendingPaths == nil {
		p.pendingPaths = make(map[string]PathChangeEntry, len(events))
	}
	for _, ev := range events {
		if ev.Path == "" {
			continue
		}
		entry := PathChangeEntry{
			Action:    ev.Action,
			Timestamp: ev.Timestamp,
			Digest:    ev.Digest,
		}
		if entry.Action == "" {
			entry.Action = ChangeActionModified
		}
		if entry.Timestamp.IsZero() {
			entry.Timestamp = now
		}
		p.pendingPaths[ev.Path] = entry
	}
	coalesce := p.cfg.coalesceWindow
	p.notifyMu.Unlock()

	if idx != nil {
		idx.Invalidate()
	}
	if srv == nil {
		return nil
	}

	if coalesce <= 0 {
		p.flush()
		return nil
	}
	p.notifyMu.Lock()
	p.scheduleFlushLocked(coalesce)
	p.notifyMu.Unlock()
	return nil
}

// Refresh signals "something in the underlying content changed but I
// don't know what." It walks the FS again, so a skill added or removed
// since the last walk appears in or leaves resources/list and skills/list,
// and a changed SKILL.md frontmatter shows in both. Then it bumps the
// version counter, invalidates the Indexer cache, and (subject to coalesce
// + throttle) broadcasts an empty-paths
// notifications/resources/list_changed event. Subscribers seeing an
// empty Paths map should re-read everything; the Version bump identifies
// the change.
//
// When the walk fails, for example on a SKILL.md whose name does not match
// its directory, the previous catalog keeps serving. Refresh still bumps
// the version and broadcasts, since other content may have changed, and
// returns the walk's error (the same typed errors NewProvider returns).
//
// Use from adopter-driven hot-reload hooks (webhook handler, build
// pipeline, manual sweep) when the caller doesn't have a precise
// changed-path list. Detectors that do have a path list should call
// NotifyChanged / NotifyChangedEvents instead so subscribers get the
// richer payload.
func (p *Provider) Refresh() error {
	rerr := p.rescan()
	return errors.Join(rerr, p.notifyChanged(nil))
}

// Close stops any pending broadcast timer, stops the fsnotify Detector
// goroutine (when WithFSWatcher is in effect) abruptly, and prevents
// future broadcasts. Idempotent. After Close, the version counter
// still bumps on NotifyChanged calls and the Indexer cache still
// invalidates (polling clients continue to see fresh state), but the
// stateful-wire broadcast goroutine is dormant and any buffered
// fsnotify events are dropped.
//
// Adopters wanting to drain in-flight events through one final flush
// before stopping should use Shutdown(ctx) instead — Close is
// process-exit semantics, Shutdown is the graceful path.
func (p *Provider) Close() error {
	p.notifyMu.Lock()
	if p.flushTimer != nil {
		p.flushTimer.Stop()
		p.flushTimer = nil
	}
	p.closed = true
	p.draining = true
	watcher := p.watcher
	p.notifyMu.Unlock()
	if watcher != nil {
		_ = watcher.close()
	}
	return nil
}

// Shutdown is the graceful counterpart to Close: when WithFSWatcher
// is in effect, signals the Detector goroutine to drain any events
// already buffered in fsnotify's channel through one final
// NotifyChangedEvents call before exiting; runs a final flush so the
// accumulated PathChanges land in one last broadcast; then closes
// timers and the watcher.
//
// Waits for the goroutine to exit or for ctx to cancel, whichever
// fires first. On ctx cancellation the watcher is still closed
// cleanly but ctx.Err() is returned so the caller knows the drain
// did not complete.
//
// Idempotent. Calling Shutdown after Close (or vice versa) is a no-op
// returning nil. Process-restart-friendly: typical use is
// signal-handler →  ctx, cancel := context.WithTimeout(ctx, 5*time.Second);
// defer cancel(); provider.Shutdown(ctx).
func (p *Provider) Shutdown(ctx context.Context) error {
	p.notifyMu.Lock()
	if p.closed && !p.draining {
		p.notifyMu.Unlock()
		return nil
	}
	p.draining = true
	watcher := p.watcher
	p.notifyMu.Unlock()

	var werr error
	if watcher != nil {
		werr = watcher.shutdown(ctx)
	}

	p.flush()

	p.notifyMu.Lock()
	if p.flushTimer != nil {
		p.flushTimer.Stop()
		p.flushTimer = nil
	}
	p.closed = true
	p.notifyMu.Unlock()

	return werr
}

// scheduleFlushLocked sets or resets the flush timer to fire after d.
// Caller must hold p.notifyMu.
func (p *Provider) scheduleFlushLocked(d time.Duration) {
	if p.flushTimer != nil {
		p.flushTimer.Reset(d)
		return
	}
	p.flushTimer = time.AfterFunc(d, p.flush)
}

// flush snapshots the pending path set and broadcasts
// notifications/resources/list_changed with the typed PathsChangedPayload
// under params._meta[MetaKeyPathsChanged]. Honors WithMinBroadcastInterval
// by deferring to last+interval when the previous broadcast was too
// recent.
func (p *Provider) flush() {
	p.notifyMu.Lock()
	if p.closed {
		p.notifyMu.Unlock()
		return
	}
	now := time.Now()
	if p.cfg.minBroadcastInterval > 0 {
		elapsed := now.Sub(p.lastBroadcast)
		if !p.lastBroadcast.IsZero() && elapsed < p.cfg.minBroadcastInterval {
			p.scheduleFlushLocked(p.cfg.minBroadcastInterval - elapsed)
			p.notifyMu.Unlock()
			return
		}
	}
	pending := p.pendingPaths
	p.pendingPaths = nil
	rescan := p.rescanPending
	p.rescanPending = false
	p.lastBroadcast = now
	srv := p.srv
	p.notifyMu.Unlock()

	if srv == nil {
		return
	}
	if rescan {
		p.flushRescan()
	}

	p.versionMu.RLock()
	version := p.version
	p.versionMu.RUnlock()

	payload := PathsChangedPayload{
		Paths:   pending,
		Version: version,
	}
	params := map[string]any{
		"_meta": map[string]any{
			MetaKeyPathsChanged: payload,
		},
	}
	srv.Broadcast(context.Background(), "notifications/resources/list_changed", params)
}

// flushRescan runs a walk that NotifyChangedEvents deferred. On success it
// bumps the version and invalidates the Indexer, since both moved before
// the catalog did.
func (p *Provider) flushRescan() {
	if err := p.rescan(); err != nil {
		slog.Warn("skills: rescan failed; the previous catalog keeps serving", "err", err)
		if h := p.cfg.fsWatcherErrHandler; h != nil {
			h(fmt.Errorf("skills: rescan: %w", err))
		}
		return
	}
	p.versionMu.Lock()
	p.version++
	idx := p.indexer
	p.versionMu.Unlock()
	if idx != nil {
		idx.Invalidate()
	}
}

// skillURIValidationMiddleware short-circuits resources/read and
// resources/directory/read requests whose uri is shaped like a skill://
// URI but fails ParseURI — most importantly URIs that smuggle in dot
// segments (".", ".."). Without this gate, traversal probes fall
// through to the registry's exact-match lookup and surface as the
// generic "unknown resource" InvalidParams response, indistinguishable
// from a typo. With the gate, traversal probes return InvalidParams
// with an explicit ErrPathTraversal-derived message, so audit logs and
// host clients can act on the signal.
//
// Pass-through cases (next is invoked unchanged):
//   - any method other than resources/read or resources/directory/read
//   - resources/read of a non-skill:// URI (the server may host
//     additional resource schemes alongside Skills)
//   - params that don't parse as the read envelope (the dispatcher's
//     own error path handles that — duplicating here would compete)
//
// Registered outermost in Provider.RegisterWith because middleware is
// append-only and runs in registration order; placing the validator
// last keeps it innermost-but-still-before-routing, which is the right
// position for input shaping.
func skillURIValidationMiddleware(ctx context.Context, req *core.Request, next server.MiddlewareFunc) (*core.Response, error) {
	switch req.Method {
	case "resources/read", MethodResourcesDirectoryRead:
	default:
		return next(ctx, req)
	}
	var envelope struct {
		URI string `json:"uri"`
	}
	if err := req.Params.Bind(&envelope); err != nil {
		return next(ctx, req)
	}
	if !strings.HasPrefix(envelope.URI, Scheme+"://") {
		return next(ctx, req)
	}
	if _, err := ParseURI(envelope.URI); err != nil {
		return core.NewErrorResponse(req.ID, core.ErrCodeInvalidParams,
			fmt.Sprintf("invalid skill URI %q: %v", envelope.URI, err)), nil
	}
	return next(ctx, req)
}

func (p *Provider) defFor(r *resourceEntry) core.ResourceDef {
	def := core.ResourceDef{
		URI:      r.URI,
		Name:     path.Base(r.fsPath),
		MimeType: r.mimeType,
	}
	if r.isManifest || r.isArchive {
		def.Name = r.skill.fm.Name
		def.Description = r.skill.fm.Description
		if len(r.skill.fm.Extra) > 0 && p.cfg.metaPrefix != "" {
			def.Annotations = make(map[string]any, len(r.skill.fm.Extra))
			for k, v := range r.skill.fm.Extra {
				def.Annotations[p.cfg.metaPrefix+k] = v
			}
		}
	}
	return def
}

func (p *Provider) makeHandler(r *resourceEntry) core.ResourceHandler {
	return func(ctx core.ResourceContext, req core.ResourceRequest) (core.ResourceResult, error) {
		if r.isArchive {
			data, err := packSkill(p.cfg.fsys, r.fsPath, p.cfg.archiveMode, &p.cfg)
			if err != nil {
				return core.ResourceResult{}, fmt.Errorf("skills: pack %s: %w", r.fsPath, err)
			}
			return core.ResourceResult{
				Contents: []core.ResourceReadContent{{
					URI:      r.URI,
					MimeType: r.mimeType,
					Blob:     base64.StdEncoding.EncodeToString(data),
				}},
			}, nil
		}
		f, err := p.cfg.fsys.Open(r.fsPath)
		if err != nil {
			return core.ResourceResult{}, fmt.Errorf("skills: open %s: %w", r.fsPath, err)
		}
		defer f.Close()
		buf, err := io.ReadAll(f)
		if err != nil {
			return core.ResourceResult{}, fmt.Errorf("skills: read %s: %w", r.fsPath, err)
		}
		content := core.ResourceReadContent{URI: r.URI, MimeType: r.mimeType}
		if isTextMime(r.mimeType) {
			content.Text = string(buf)
		} else {
			content.Blob = base64.StdEncoding.EncodeToString(buf)
		}
		return core.ResourceResult{Contents: []core.ResourceReadContent{content}}, nil
	}
}

func detectMimeType(segs []string) string {
	last := segs[len(segs)-1]
	if last == ManifestFilename {
		return "text/markdown"
	}
	ext := path.Ext(last)
	switch ext {
	case ".md":
		return "text/markdown"
	case ".json":
		return "application/json"
	case ".py":
		return "text/x-python"
	case ".js":
		return "application/javascript"
	case ".html":
		return "text/html"
	case ".css":
		return "text/css"
	case ".txt":
		return "text/plain"
	}
	if mt := mime.TypeByExtension(ext); mt != "" {
		return mt
	}
	return "application/octet-stream"
}

func isTextMime(mt string) bool {
	if strings.HasPrefix(mt, "text/") {
		return true
	}
	switch {
	case strings.HasPrefix(mt, "application/json"):
		return true
	case strings.HasPrefix(mt, "application/javascript"):
		return true
	case strings.HasPrefix(mt, "application/xml"):
		return true
	}
	return false
}

func splitNonEmpty(s, sep string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, sep)
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
