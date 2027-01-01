module github.com/panyam/mcpkit/experimental/ext/events/stores/redis

go 1.26.11

replace github.com/panyam/mcpkit => ../../../../..

replace github.com/panyam/mcpkit/experimental/ext/events => ../..

replace github.com/panyam/mcpkit/stores/redis => ../../../../../stores/redis

require (
	github.com/alicebob/miniredis/v2 v2.41.0
	github.com/panyam/eventkit/redis v0.0.2
	github.com/panyam/mcpkit v0.9.2
	github.com/panyam/mcpkit/experimental/ext/events v0.9.2
	github.com/panyam/mcpkit/stores/redis v0.9.2
	github.com/redis/go-redis/v9 v9.24.1
	github.com/stretchr/testify v1.12.1
)

require (
	github.com/bahlo/generic-list-go v0.2.0 // indirect
	github.com/buger/jsonparser v1.8.0 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/fernet/fernet-go v0.0.0-20240119011108-303da6aec611 // indirect
	github.com/golang-jwt/jwt/v5 v5.4.0 // indirect
	github.com/gorilla/websocket v1.5.4-0.20240701034025-d67f41855da4 // indirect
	github.com/invopop/jsonschema v0.14.0 // indirect
	github.com/panyam/eventkit v0.0.2 // indirect
	github.com/panyam/gocurrent v0.1.8 // indirect
	github.com/panyam/goutils v0.1.21 // indirect
	github.com/panyam/oneauth v0.4.8 // indirect
	github.com/panyam/servicekit v0.2.20 // indirect
	github.com/pb33f/go-yaml v0.2.0 // indirect
	github.com/pb33f/ordered-map/v2 v2.3.2 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	github.com/yuin/gopher-lua v1.1.2 // indirect
	go.uber.org/atomic v1.12.0 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	golang.org/x/time v0.16.0 // indirect
)
