package main

// Groups extension client drivers (progressive-disclosure WG draft, #1726).
//
// The harness is the server and grades which groups/* requests arrive. Both
// scenarios get the same driver, because the contract is the same: connect,
// list tools, and if the server advertised groups, walk every group it can
// reach. groups.Client decides whether to send groups/*, and Walk decides
// when to stop on a cycle, so the suite grades the library and not this file.

import (
	"context"
	"errors"
	"fmt"

	"github.com/panyam/mcpkit/client"
	"github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/experimental/ext/groups"
)

var groupsDrivers = map[string]func(serverURL string) error{
	"groups-client-unadvertised": driveGroups,
	"groups-client-cycle":        driveGroups,
}

func driveGroups(serverURL string) error {
	ctx := context.Background()
	c := client.NewClient(serverURL,
		core.ClientInfo{Name: "mcpkit-testclient", Version: "0.1.0"},
		groups.ClientOption(),
	)
	if err := c.Connect(ctx); err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer c.Close()

	if _, err := c.ListTools(ctx); err != nil {
		return fmt.Errorf("tools/list: %w", err)
	}

	gc := groups.NewClient(c)
	top, err := gc.List(ctx)
	if errors.Is(err, groups.ErrNotAdvertised) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, g := range top {
		if err := gc.Walk(ctx, g.Name, func(string, groups.GetGroupResult) error { return nil }); err != nil {
			return err
		}
	}
	return nil
}
