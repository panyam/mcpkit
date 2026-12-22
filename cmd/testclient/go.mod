module github.com/panyam/mcpkit/cmd/testclient

go 1.26.11

require (
	github.com/panyam/mcpkit v0.8.38
	github.com/panyam/mcpkit/experimental/ext/groups v0.8.38
	github.com/panyam/mcpkit/ext/auth v0.8.38
	github.com/panyam/oneauth v0.4.1
)

require (
	github.com/alexedwards/scs/v2 v2.9.0 // indirect
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/kr/pretty v0.3.1 // indirect
	golang.org/x/net v0.64.0 // indirect
	gopkg.in/check.v1 v1.0.0-20201130134442-10cb98267c6c // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

require (
	github.com/bahlo/generic-list-go v0.2.0 // indirect
	github.com/buger/jsonparser v1.6.1 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/fernet/fernet-go v0.0.0-20240119011108-303da6aec611 // indirect
	github.com/golang-jwt/jwt/v5 v5.3.1 // indirect
	github.com/gorilla/websocket v1.5.4-0.20240701034025-d67f41855da4 // indirect
	github.com/invopop/jsonschema v0.14.0 // indirect
	github.com/panyam/gocurrent v0.1.5 // indirect
	github.com/panyam/goutils v0.1.17 // indirect
	github.com/panyam/mcpkit/ext/skills v0.8.38
	github.com/panyam/servicekit v0.2.10 // indirect
	github.com/pb33f/ordered-map/v2 v2.3.1 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	go.opentelemetry.io/otel v1.47.0 // indirect
	go.opentelemetry.io/otel/trace v1.47.0 // indirect
	go.yaml.in/yaml/v4 v4.0.0-rc.6 // indirect
	golang.org/x/crypto v0.60.0 // indirect
	golang.org/x/oauth2 v0.37.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	golang.org/x/time v0.16.0 // indirect
)

replace github.com/panyam/mcpkit => ../..

replace github.com/panyam/mcpkit/ext/auth => ../../ext/auth

replace github.com/panyam/mcpkit/ext/skills => ../../ext/skills

replace github.com/panyam/mcpkit/experimental/ext/groups => ../../experimental/ext/groups
