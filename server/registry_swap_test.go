package server

import (
	"context"
	"encoding/json"
	"testing"

	core "github.com/panyam/mcpkit/core"
)

func staticResource(uri, text string) Resource {
	return Resource{
		ResourceDef: core.ResourceDef{URI: uri, Name: uri},
		Handler: func(ctx core.ResourceContext, req core.ResourceRequest) (core.ResourceResult, error) {
			return core.ResourceResult{Contents: []core.ResourceReadContent{{URI: req.URI, Text: text}}}, nil
		},
	}
}

func listResourceURIs(t *testing.T, d *Dispatcher) []string {
	t.Helper()
	resp := d.Dispatch(context.Background(), &core.Request{
		JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: "resources/list",
	})
	if resp.Error != nil {
		t.Fatalf("resources/list: %s", resp.Error.Message)
	}
	raw, _ := core.MarshalJSON(resp.Result)
	var result struct {
		Resources []core.ResourceDef `json:"resources"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	var uris []string
	for _, r := range result.Resources {
		uris = append(uris, r.URI)
	}
	return uris
}

func TestSwapResources_AddsReplacesAndRemoves(t *testing.T) {
	d := testDynamicDispatcher()
	d.Reg.AddResource(staticResource("test://keep", "v1").ResourceDef, staticResource("test://keep", "v1").Handler)
	d.Reg.AddResource(staticResource("test://gone", "x").ResourceDef, staticResource("test://gone", "x").Handler)

	d.Reg.SwapResources(
		[]Resource{staticResource("test://keep", "v2"), staticResource("test://new", "n")},
		[]string{"test://gone", "test://never-there"},
	)

	got := listResourceURIs(t, d)
	want := []string{"test://keep", "test://new"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("resources/list = %v, want %v", got, want)
	}

	resp := d.Dispatch(context.Background(), &core.Request{
		JSONRPC: "2.0", ID: json.RawMessage(`2`), Method: "resources/read",
		Params: core.NewRawJSON(json.RawMessage(`{"uri":"test://keep"}`)),
	})
	if resp.Error != nil {
		t.Fatalf("resources/read: %s", resp.Error.Message)
	}
	raw, _ := core.MarshalJSON(resp.Result)
	var res core.ResourceResult
	_ = json.Unmarshal(raw, &res)
	if len(res.Contents) != 1 || res.Contents[0].Text != "v2" {
		t.Fatalf("test://keep read %+v, want the replaced handler's v2", res.Contents)
	}
}

func TestSwapResources_SendsNoListChanged(t *testing.T) {
	srv, captured := testDynamicServer()
	srv.Registry().SwapResources(
		[]Resource{staticResource("test://a", "a"), staticResource("test://b", "b")},
		[]string{"test://a"},
	)
	if methods := captured(); len(methods) != 0 {
		t.Fatalf("SwapResources broadcast %v, want nothing", methods)
	}
}
