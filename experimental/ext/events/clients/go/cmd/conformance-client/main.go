// Command conformance-client drives this SDK through the events-client-*
// scenarios in modelcontextprotocol/conformance (#540). The runner launches it
// with the scenario's server URL as the only argument:
//
//	node dist/index.js client --scenario events-client-push \
//	  --command 'go run ./cmd/conformance-client'
//
// It is deliberately thin. Every behaviour the scenarios grade (drain, poll
// floor, dead-stream reconnect, refresh, cursor handling) has to come from the
// SDK, so the driver only does what an application would: check the
// capability, list, subscribe in the mode each descriptor names, wait, stop.
// A red check is a finding about the SDK, not something to patch here.
//
// It lives in this module rather than in cmd/testclient so the root mcpkit
// module does not have to depend on experimental/.
package main

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/panyam/mcpkit/client"
	"github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/experimental/ext/events"
	eventsclient "github.com/panyam/mcpkit/experimental/ext/events/clients/go"
)

const eventsExtensionID = "io.modelcontextprotocol/events"

// Revisions that use the stateless SEP-2575 lifecycle.
var statelessVersions = map[string]bool{"2026-07-28": true}

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: conformance-client <server-url>")
	}
	serverURL := os.Args[1]
	log.Printf("scenario=%s server=%s", os.Getenv("MCP_CONFORMANCE_SCENARIO"), serverURL)

	ctx, cancel := context.WithTimeout(context.Background(), runDuration())
	defer cancel()

	// On notifications/events/list_changed the client SHOULD call events/list
	// again. Re-listing is the application's part of the rule; the SDK only
	// delivers the notification.
	var c *client.Client
	relist := func() {
		if _, err := c.Call(ctx, "events/list", map[string]any{}); err != nil {
			log.Printf("events/list after list_changed: %v", err)
		}
	}

	stateless := statelessVersions[os.Getenv("MCP_CONFORMANCE_PROTOCOL_VERSION")]
	opts := []client.ClientOption{client.WithClientLogging(log.Default())}
	if stateless {
		opts = append(opts, client.WithClientMode(client.ClientModeStateless))
	} else {
		// The legacy session wire has no subscriptions/listen; a broadcast
		// arrives on the standalone GET stream, which the client only opens
		// when asked.
		opts = append(opts, client.WithGetSSEStream(), client.WithNotificationCallback(func(method string, _ any) {
			if method == "notifications/events/list_changed" {
				relist()
			}
		}))
	}
	c = client.NewClient(serverURL,
		core.ClientInfo{Name: "mcpkit-events-conformance", Version: "0.1.0"}, opts...)
	if err := c.Connect(context.Background()); err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer c.Close()

	if !c.ServerSupportsExtension(eventsExtensionID) {
		log.Printf("server does not declare %s; nothing to do", eventsExtensionID)
		return
	}

	// SEP-3415 delivers list_changed only on a subscriptions/listen stream
	// that asked for it, so opt in when the server says it sends one.
	if settings, _ := c.ServerExtensionCapability(eventsExtensionID); stateless && settings["listChanged"] == true {
		watch, err := eventsclient.WatchListChanged(ctx, c, relist)
		if err != nil {
			log.Printf("subscriptions/listen for %s: %v", events.ListChangedFilterKey, err)
		} else {
			defer watch.Stop()
		}
	}

	// Through the SDK's List, which drops event types with invalid
	// x-mcp-header annotations and remembers each type's Mcp-Param headers.
	defs, err := eventsclient.List(ctx, c)
	if err != nil {
		log.Fatalf("events/list: %v", err)
	}

	args := eventArguments()
	var receiverURL string
	for _, d := range defs {
		if len(d.Delivery) == 0 {
			continue
		}
		switch d.Delivery[0] {
		case "push":
			stream, err := eventsclient.Stream(ctx, c, eventsclient.StreamOptions{EventName: d.Name, Arguments: args[d.Name], Heartbeat: suggestedHeartbeat()})
			if err != nil {
				log.Printf("events/stream %s: %v", d.Name, err)
				continue
			}
			defer stream.Stop()
		case "webhook":
			if receiverURL == "" {
				receiverURL = startReceiver()
			}
			sub, err := eventsclient.Subscribe(ctx, c, eventsclient.SubscribeOptions{
				EventName:   d.Name,
				CallbackURL: receiverURL,
				Arguments:   args[d.Name],
			})
			if err != nil {
				log.Printf("events/subscribe %s: %v", d.Name, err)
				continue
			}
			defer sub.Stop()
		case "poll":
			poll, err := eventsclient.Poll(ctx, c, eventsclient.PollOptions{
				EventName: d.Name,
				Arguments: args[d.Name],
			})
			if err != nil {
				log.Printf("events/poll %s: %v", d.Name, err)
				continue
			}
			defer poll.Stop()
		default:
			log.Printf("%s: unknown delivery mode %q", d.Name, d.Delivery[0])
		}
	}

	<-ctx.Done()
}

// runDuration is context.durationMs from MCP_CONFORMANCE_CONTEXT, the length
// of the scenario's script.
func runDuration() time.Duration {
	var ctx struct {
		DurationMs int `json:"durationMs"`
	}
	_ = json.Unmarshal([]byte(os.Getenv("MCP_CONFORMANCE_CONTEXT")), &ctx)
	if ctx.DurationMs <= 0 {
		ctx.DurationMs = 8000
	}
	return time.Duration(ctx.DurationMs) * time.Millisecond
}

// suggestedHeartbeat is context.heartbeatMs from MCP_CONFORMANCE_CONTEXT, the
// interval a scenario wants the client to suggest on events/stream. Zero, the
// default, suggests nothing.
func suggestedHeartbeat() time.Duration {
	var ctx struct {
		HeartbeatMs int `json:"heartbeatMs"`
	}
	_ = json.Unmarshal([]byte(os.Getenv("MCP_CONFORMANCE_CONTEXT")), &ctx)
	return time.Duration(ctx.HeartbeatMs) * time.Millisecond
}

// eventArguments is context.eventArguments from MCP_CONFORMANCE_CONTEXT: the
// arguments to subscribe with, keyed by event type name. The
// events-client-mcp-param scenario uses it to grade the Mcp-Param headers the
// SDK derives from them. A type with no entry subscribes with no arguments.
func eventArguments() map[string]map[string]any {
	var ctx struct {
		EventArguments map[string]map[string]any `json:"eventArguments"`
	}
	_ = json.Unmarshal([]byte(os.Getenv("MCP_CONFORMANCE_CONTEXT")), &ctx)
	return ctx.EventArguments
}

// startReceiver serves a callback that accepts every delivery. The webhook
// scenario grades only the subscribe calls, so verifying deliveries here would
// test nothing.
func startReceiver() string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatalf("receiver: %v", err)
	}
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	return "http://" + ln.Addr().String() + "/events"
}
