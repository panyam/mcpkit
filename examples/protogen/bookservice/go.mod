module github.com/panyam/mcpkit/examples/protogen/bookservice

go 1.26.11

require (
	github.com/panyam/mcpkit v0.8.25
	github.com/panyam/mcpkit/experimental/ext/protogen v0.8.25
	github.com/stretchr/testify v1.12.1
	google.golang.org/protobuf v1.36.12
)

require (
	github.com/bahlo/generic-list-go v0.2.0 // indirect
	github.com/buger/jsonparser v1.6.1 // indirect
	github.com/gorilla/websocket v1.5.4-0.20240701034025-d67f41855da4 // indirect
	github.com/invopop/jsonschema v0.14.0 // indirect
	github.com/panyam/gocurrent v0.1.4 // indirect
	github.com/panyam/goutils v0.1.16 // indirect
	github.com/panyam/protokit v0.0.5 // indirect
	github.com/panyam/servicekit v0.2.8 // indirect
	github.com/pb33f/go-yaml v0.2.0 // indirect
	github.com/pb33f/ordered-map/v2 v2.3.2 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	golang.org/x/time v0.16.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261201194521-28d205f37f71 // indirect
	google.golang.org/grpc v1.85.0 // indirect
)

replace github.com/panyam/mcpkit => ../../..

replace github.com/panyam/mcpkit/experimental/ext/protogen => ../../../experimental/ext/protogen
