package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	mcpcore "github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/server"
	"github.com/panyam/mcpkit/server/stateless"
	"github.com/stretchr/testify/assert"
)

// Regression test for GHSA-xq7g-mxr8-g33m. A request that lost its claims to
// another request with the same token passed RequireScopes and AcceptAnyScope,
// which let a caller through when there are no claims.
func TestScopeGate_ConcurrentRequestsWithOneToken(t *testing.T) {
	const workers, callsEach = 32, 100
	const body = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"purge","arguments":{},"_meta":{` +
		`"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`

	for gate, challenge := range map[string]mcpcore.ScopeChallengeFunc{
		"RequireScopes":  mcpcore.RequireScopes("write"),
		"AcceptAnyScope": mcpcore.AcceptAnyScope("write", "admin"),
	} {
		t.Run(gate, func(t *testing.T) {
			// newRequest's token has only the read scope.
			eachClaimsValidator(t, func(t *testing.T, v claimsValidator, newRequest func() *http.Request) {
				srv := server.NewServer(mcpcore.ServerInfo{Name: "test", Version: "1"}, server.WithAuth(v))
				srv.UseMiddleware(NewScopeMiddleware(srv.Registry()))
				var ran, notForbidden atomic.Int64
				srv.RegisterTool(mcpcore.ToolDef{Name: "purge", ScopeChallenge: challenge},
					func(mcpcore.ToolContext, mcpcore.ToolRequest) (mcpcore.ToolResponse, error) {
						ran.Add(1)
						return mcpcore.TextResult("purged"), nil
					})
				ts := httptest.NewServer(srv.Handler(server.WithStreamableHTTP(true), server.WithStatelessMode(stateless.ModeStateless)))
				defer ts.Close()
				client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: workers}}
				defer client.CloseIdleConnections()
				authorization := newRequest().Header.Get("Authorization")

				var wg sync.WaitGroup
				for range workers {
					wg.Go(func() {
						for range callsEach {
							req, _ := http.NewRequest("POST", ts.URL+"/mcp", strings.NewReader(body))
							req.Header.Set("Authorization", authorization)
							req.Header.Set("Content-Type", "application/json")
							req.Header.Set("Accept", mcpcore.StreamableHTTPAccept)
							req.Header.Set("MCP-Protocol-Version", "2026-07-28")
							req.Header.Set("Mcp-Method", "tools/call")
							req.Header.Set("Mcp-Name", "purge")
							resp, err := client.Do(req)
							if err != nil {
								notForbidden.Add(1)
								continue
							}
							resp.Body.Close()
							if resp.StatusCode != http.StatusForbidden {
								notForbidden.Add(1)
							}
						}
					})
				}
				wg.Wait()
				assert.Zero(t, ran.Load(), "calls that ran without the write scope, of %d", workers*callsEach)
				assert.Zero(t, notForbidden.Load(), "calls that got something other than a 403")
			})
		})
	}
}
