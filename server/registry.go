package server

import (
	"fmt"
	"sync"

	core "github.com/panyam/mcpkit/core"
)

// RegistryChangeFunc is called after a registry mutation with the
// notification method that should be broadcast (e.g.,
// "notifications/tools/list_changed").
type RegistryChangeFunc func(method string)

// Registry holds all tool, resource, prompt, and completion registrations.
// Shared by reference across all session Dispatchers so that dynamic
// adds/removes are immediately visible to every session.
// Protected by mu: readers (list/call handlers) acquire RLock,
// writers (AddTool/RemoveTool etc.) acquire Lock.
//
// When OnChange is set, it is called after every mutation with the
// appropriate list_changed notification method. The Server wires this
// to Broadcast so that connected clients are notified automatically.
type Registry struct {
	mu       sync.RWMutex
	OnChange RegistryChangeFunc // called after mutations; nil = no notification

	tools     map[string]toolEntry
	toolOrder []string

	resources     map[string]resourceEntry
	resourceOrder []string
	templates     map[string]templateEntry
	templateOrder []string

	prompts     map[string]promptEntry
	promptOrder []string

	completions map[string]core.CompletionHandler // key: "ref/prompt:name" or "ref/resource:uri"

	paramSchemas map[string]ParamSchemaResolver // key: JSON-RPC method
}

// ParamSchemaResolver returns the inputSchema of the entity that params.name
// addresses, for Mcp-Param-* validation. ok is false for an unknown name: the
// request then passes the header check, and the method's handler answers it.
type ParamSchemaResolver func(name string) (inputSchema any, ok bool)

// NewRegistry creates an empty registry with initialized maps.
func NewRegistry() *Registry {
	return &Registry{
		tools:       make(map[string]toolEntry),
		resources:   make(map[string]resourceEntry),
		templates:   make(map[string]templateEntry),
		prompts:     make(map[string]promptEntry),
		completions: make(map[string]core.CompletionHandler),
	}
}

// notify calls OnChange if set. Must be called outside the write lock.
func (r *Registry) notify(method string) {
	if r.OnChange != nil {
		r.OnChange(method)
	}
}

// SetParamSchemaResolver makes requests on method subject to SEP-2243 custom
// header validation, as tools/call is. The method's params must carry `name`
// and `arguments` the way tools/call does. Each property of the resolved
// inputSchema annotated with `x-mcp-header` must then be mirrored by its
// Mcp-Param-{Name} header on the Streamable HTTP wires, or the transport
// answers HTTP 400 with HeaderMismatch (-32020) before the handler runs.
// A nil fn removes the method's resolver. tools/call always uses the tool
// registry and ignores this.
func (r *Registry) SetParamSchemaResolver(method string, fn ParamSchemaResolver) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if fn == nil {
		delete(r.paramSchemas, method)
		return
	}
	if r.paramSchemas == nil {
		r.paramSchemas = make(map[string]ParamSchemaResolver)
	}
	r.paramSchemas[method] = fn
}

// hasParamResolver reports whether an extension registered a
// ParamSchemaResolver for method.
func (r *Registry) hasParamResolver(method string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.paramSchemas[method] != nil
}

// paramSchema returns the inputSchema whose annotations a request on method
// for name must mirror: the tool's for tools/call, otherwise what the
// method's resolver returns. ok is false for an unknown name or method.
func (r *Registry) paramSchema(method, name string) (schema any, ok bool) {
	if method == "tools/call" {
		def, found := r.ToolDef(name)
		return def.InputSchema, found
	}
	r.mu.RLock()
	fn := r.paramSchemas[method]
	r.mu.RUnlock()
	if fn == nil {
		return nil, false
	}
	return fn(name)
}

// ToolDef returns the definition for a registered tool, or false if not found.
// Read-only accessor for use by middleware and extensions that need to inspect
// tool metadata (e.g., Execution.TaskSupport) without access to the handler
// or compiled schema.
func (r *Registry) ToolDef(name string) (core.ToolDef, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.tools[name]
	if !ok {
		return core.ToolDef{}, false
	}
	return entry.def, true
}

// ResourceDef returns the definition for a registered resource, or false if
// no resource is registered at that exact URI. Templates are not consulted;
// see ResourceTemplateDefFor.
func (r *Registry) ResourceDef(uri string) (core.ResourceDef, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.resources[uri]
	if !ok {
		return core.ResourceDef{}, false
	}
	return entry.def, true
}

// ResourceTemplateDefFor returns the definition of the first registered
// template whose URI template matches uri, or false when none does.
//
// Resolution deliberately mirrors the dispatcher: exact resources win over
// templates, and among templates the first match in registration order wins.
// A caller that resolves differently from the dispatcher would gate one
// definition and then execute another, which is how authorization bugs happen.
func (r *Registry) ResourceTemplateDefFor(uri string) (core.ResourceTemplate, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, tmplURI := range r.templateOrder {
		entry := r.templates[tmplURI]
		if _, matched := matchTemplate(entry.def.URITemplate, uri); matched {
			return entry.def, true
		}
	}
	return core.ResourceTemplate{}, false
}

// PromptDef returns the definition for a registered prompt, or false if not
// found.
func (r *Registry) PromptDef(name string) (core.PromptDef, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.prompts[name]
	if !ok {
		return core.PromptDef{}, false
	}
	return entry.def, true
}

// SetToolCallbacks associates per-tool task callbacks with a registered tool.
// The tool must already be registered. Thread-safe.
func (r *Registry) SetToolCallbacks(name string, cb *TaskCallbacks) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.tools[name]
	if !ok {
		return
	}
	entry.taskCallbacks = cb
	r.tools[name] = entry
}

// ToolCallbacks returns the per-tool task callbacks for a tool, or nil.
func (r *Registry) ToolCallbacks(name string) *TaskCallbacks {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.tools[name]
	if !ok {
		return nil
	}
	return entry.taskCallbacks
}

// AddTool adds a tool to the registry. Thread-safe.
// Broadcasts notifications/tools/list_changed if OnChange is set.
//
// If def.InputSchema is set, it is compiled at registration time. Invalid
// schemas are rejected with a descriptive error (fail-fast). Compiled
// schemas are cached on the internal tool entry and used by the dispatcher
// to validate arguments before handler invocation.
func (r *Registry) AddTool(def core.ToolDef, handler core.ToolHandler) error {
	compiled, err := compileSchema(def.InputSchema)
	if err != nil {
		return fmt.Errorf("tool %q: invalid input schema: %w", def.Name, err)
	}
	r.mu.Lock()
	_, exists := r.tools[def.Name]
	r.tools[def.Name] = toolEntry{def: def, handler: handler, schema: compiled}
	if !exists {
		r.toolOrder = append(r.toolOrder, def.Name)
	}
	r.mu.Unlock()
	r.notify("notifications/tools/list_changed")
	return nil
}

// RemoveTool removes a tool by name. Returns true if it existed. Thread-safe.
// Broadcasts notifications/tools/list_changed if the tool was removed.
func (r *Registry) RemoveTool(name string) bool {
	r.mu.Lock()
	_, ok := r.tools[name]
	if ok {
		delete(r.tools, name)
		r.toolOrder = removeFromOrder(r.toolOrder, name)
	}
	r.mu.Unlock()
	if ok {
		r.notify("notifications/tools/list_changed")
	}
	return ok
}

// AddResource adds a resource to the registry. Thread-safe.
// Broadcasts notifications/resources/list_changed if OnChange is set.
func (r *Registry) AddResource(def core.ResourceDef, handler core.ResourceHandler) {
	r.mu.Lock()
	_, exists := r.resources[def.URI]
	r.resources[def.URI] = resourceEntry{def: def, handler: handler}
	if !exists {
		r.resourceOrder = append(r.resourceOrder, def.URI)
	}
	r.mu.Unlock()
	r.notify("notifications/resources/list_changed")
}

// RemoveResource removes a resource by URI. Returns true if it existed. Thread-safe.
// Broadcasts notifications/resources/list_changed if the resource was removed.
func (r *Registry) RemoveResource(uri string) bool {
	r.mu.Lock()
	_, ok := r.resources[uri]
	if ok {
		delete(r.resources, uri)
		r.resourceOrder = removeFromOrder(r.resourceOrder, uri)
	}
	r.mu.Unlock()
	if ok {
		r.notify("notifications/resources/list_changed")
	}
	return ok
}

// SwapResources adds or replaces each resource in add and removes each URI
// in remove, under one lock. Readers see either none of the change or all of
// it. A URI in both lists ends up removed. Removing an unknown URI is a no-op.
//
// SwapResources never calls OnChange. A caller that rebuilds a whole set of
// resources at once, such as a skills provider rescanning its directory,
// sends one notifications/resources/list_changed of its own. With
// AddResource and RemoveResource it would send one per resource instead.
func (r *Registry) SwapResources(add []Resource, remove []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, res := range add {
		if _, exists := r.resources[res.URI]; !exists {
			r.resourceOrder = append(r.resourceOrder, res.URI)
		}
		r.resources[res.URI] = resourceEntry{def: res.ResourceDef, handler: res.Handler}
	}
	for _, uri := range remove {
		if _, ok := r.resources[uri]; ok {
			delete(r.resources, uri)
			r.resourceOrder = removeFromOrder(r.resourceOrder, uri)
		}
	}
}

// AddResourceTemplate adds a resource template to the registry. Thread-safe.
// Broadcasts notifications/resources/list_changed if OnChange is set.
func (r *Registry) AddResourceTemplate(def core.ResourceTemplate, handler core.TemplateHandler) {
	r.mu.Lock()
	_, exists := r.templates[def.URITemplate]
	r.templates[def.URITemplate] = templateEntry{def: def, handler: handler}
	if !exists {
		r.templateOrder = append(r.templateOrder, def.URITemplate)
	}
	r.mu.Unlock()
	r.notify("notifications/resources/list_changed")
}

// RemoveResourceTemplate removes a resource template by URI template.
// Returns true if it existed. Thread-safe.
// Broadcasts notifications/resources/list_changed if the template was removed.
func (r *Registry) RemoveResourceTemplate(uriTemplate string) bool {
	r.mu.Lock()
	_, ok := r.templates[uriTemplate]
	if ok {
		delete(r.templates, uriTemplate)
		r.templateOrder = removeFromOrder(r.templateOrder, uriTemplate)
	}
	r.mu.Unlock()
	if ok {
		r.notify("notifications/resources/list_changed")
	}
	return ok
}

// AddPrompt adds a prompt to the registry. Thread-safe.
// Broadcasts notifications/prompts/list_changed if OnChange is set.
//
// Compiles any per-argument Schema fields at registration time. Arguments
// without a Schema bypass validation. Invalid schemas are rejected with
// a descriptive error (fail-fast).
func (r *Registry) AddPrompt(def core.PromptDef, handler core.PromptHandler) error {
	var argSchemas map[string]*compiledSchema
	for _, arg := range def.Arguments {
		if arg.Schema == nil {
			continue
		}
		compiled, err := compileSchema(arg.Schema)
		if err != nil {
			return fmt.Errorf("prompt %q argument %q: invalid schema: %w", def.Name, arg.Name, err)
		}
		if argSchemas == nil {
			argSchemas = make(map[string]*compiledSchema)
		}
		argSchemas[arg.Name] = compiled
	}
	r.mu.Lock()
	_, exists := r.prompts[def.Name]
	r.prompts[def.Name] = promptEntry{def: def, handler: handler, argSchemas: argSchemas}
	if !exists {
		r.promptOrder = append(r.promptOrder, def.Name)
	}
	r.mu.Unlock()
	r.notify("notifications/prompts/list_changed")
	return nil
}

// RemovePrompt removes a prompt by name. Returns true if it existed. Thread-safe.
// Broadcasts notifications/prompts/list_changed if the prompt was removed.
func (r *Registry) RemovePrompt(name string) bool {
	r.mu.Lock()
	_, ok := r.prompts[name]
	if ok {
		delete(r.prompts, name)
		r.promptOrder = removeFromOrder(r.promptOrder, name)
	}
	r.mu.Unlock()
	if ok {
		r.notify("notifications/prompts/list_changed")
	}
	return ok
}

// AddCompletion adds a completion handler. Thread-safe.
func (r *Registry) AddCompletion(refType, name string, handler core.CompletionHandler) {
	r.mu.Lock()
	r.completions[refType+":"+name] = handler
	r.mu.Unlock()
}

// removeFromOrder removes the first occurrence of key from a string slice.
func removeFromOrder(order []string, key string) []string {
	for i, v := range order {
		if v == key {
			return append(order[:i], order[i+1:]...)
		}
	}
	return order
}
